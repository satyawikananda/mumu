// Package diagnostics reports why a packaged mumu build can or cannot start.
//
// It is deliberately independent of the composition root and the player
// adapter: the caller injects the runtime and storage probes, so tests can run
// without libmpv and the report stays useful on every target.
package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"mumu/internal/mpvmanifest"
	"mumu/internal/winpe"
)

// Schema versions the JSON report. Bump it when a field changes meaning.
const Schema = 1

// Check statuses.
const (
	StatusOK    = "ok"
	StatusWarn  = "warn"
	StatusError = "error"
	StatusSkip  = "skip"
)

// RuntimeInfo is the libmpv runtime a probe loaded.
type RuntimeInfo struct {
	Library        string
	ClientAPIMajor uint64
	ClientAPIMinor uint64
}

// Config describes one report. The zero value is usable; probes are optional.
type Config struct {
	Version    string
	GOOS       string
	GOARCH     string
	Executable string
	Resources  string
	UserData   string
	Logs       string
	Portable   bool
	// Presentation is video.Mode.String(): native, software or unsupported.
	Presentation string
	// ProbeRuntime loads and validates the bundled libmpv runtime.
	ProbeRuntime func() (RuntimeInfo, error)
	// ProbeStore opens and closes the local library.
	ProbeStore func(context.Context, string) error
}

// Report is the JSON document written by --diagnostics.
type Report struct {
	Schema      int       `json:"schema"`
	GeneratedAt time.Time `json:"generated_at"`
	App         App       `json:"app"`
	Paths       Paths     `json:"paths"`
	Checks      []Check   `json:"checks"`
}

// App identifies the build under test.
type App struct {
	Version string `json:"version"`
	GOOS    string `json:"goos"`
	GOARCH  string `json:"goarch"`
}

// Paths records where the build looked.
type Paths struct {
	Executable string `json:"executable"`
	Resources  string `json:"resources"`
	UserData   string `json:"user_data"`
	Logs       string `json:"logs"`
	Store      string `json:"store"`
	Portable   bool   `json:"portable"`
}

// Check is one named observation.
type Check struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// Collect builds a report without opening a window.
func Collect(ctx context.Context, cfg Config) Report {
	if ctx == nil {
		ctx = context.Background()
	}
	if cfg.GOOS == "" {
		cfg.GOOS = runtime.GOOS
	}
	if cfg.GOARCH == "" {
		cfg.GOARCH = runtime.GOARCH
	}

	report := Report{
		Schema:      Schema,
		GeneratedAt: time.Now().UTC(),
		App:         App{Version: cfg.Version, GOOS: cfg.GOOS, GOARCH: cfg.GOARCH},
		Paths: Paths{
			Executable: cfg.Executable,
			Resources:  cfg.Resources,
			UserData:   cfg.UserData,
			Logs:       cfg.Logs,
			Portable:   cfg.Portable,
		},
	}
	if cfg.UserData != "" {
		report.Paths.Store = filepath.Join(cfg.UserData, "mumu.db")
	}

	report.Checks = append(report.Checks, checkPath("executable", cfg.Executable, false))

	if cfg.Resources != "" {
		report.Checks = append(report.Checks, checkPath("resources", cfg.Resources, true))
		report.Checks = append(report.Checks, checkRuntimeDirectory(cfg))
		report.Checks = append(report.Checks, checkSQLiteModule(cfg))
		report.Checks = append(report.Checks, checkNotices(cfg.Resources))
		if cfg.GOOS == "windows" || cfg.GOOS == "linux" {
			report.Checks = append(report.Checks, checkRuntimeManifest(cfg.Resources))
		}
	}

	report.Checks = append(report.Checks, checkPresentation(cfg.Presentation))
	report.Checks = append(report.Checks, Check{
		Name:   "portable",
		Status: StatusOK,
		Detail: fmt.Sprintf("enabled=%t", cfg.Portable),
	})

	if cfg.ProbeStore != nil && report.Paths.Store != "" {
		report.Checks = append(report.Checks, checkStore(ctx, cfg.ProbeStore, report.Paths.Store))
	}
	if cfg.ProbeRuntime != nil {
		report.Checks = append(report.Checks, checkRuntime(cfg.ProbeRuntime))
	}
	if cfg.GOOS == "windows" {
		report.Checks = append(report.Checks, checkWindowsClosure(cfg)...)
	}

	return report
}

// ExitCode maps the report to a stable process status:
// 0 healthy, 2 a required resource, 3 storage, 4 the media runtime.
func ExitCode(report Report) int {
	code := 0
	for _, check := range report.Checks {
		if check.Status != StatusError {
			continue
		}
		switch check.Name {
		case "runtime":
			if code == 0 || code == 2 {
				code = 4
			}
		case "storage":
			code = 3
		default:
			if code == 0 {
				code = 2
			}
		}
	}
	return code
}

// Write writes report to path, or to stdout for "-". A normal file is replaced
// atomically.
func Write(path string, report Report) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("encode diagnostics: %w", err)
	}
	data = append(data, '\n')

	if path == "-" {
		_, err := os.Stdout.Write(data)
		return err
	}
	if path == "" {
		return errors.New("diagnostics: empty output path")
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create diagnostics directory: %w", err)
	}
	file, err := os.CreateTemp(dir, ".diagnostics-*.tmp")
	if err != nil {
		return fmt.Errorf("create diagnostics file: %w", err)
	}
	temp := file.Name()
	defer func() { _ = os.Remove(temp) }()

	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return fmt.Errorf("protect diagnostics file: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return fmt.Errorf("write diagnostics: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close diagnostics: %w", err)
	}

	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("replace diagnostics: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		return fmt.Errorf("publish diagnostics: %w", err)
	}

	return nil
}

func checkPath(name, path string, wantDir bool) Check {
	if path == "" {
		return Check{Name: name, Status: StatusError, Detail: "path is not configured"}
	}
	info, err := os.Stat(path)
	if err != nil {
		return Check{Name: name, Status: StatusError, Detail: err.Error()}
	}
	if wantDir && !info.IsDir() {
		return Check{Name: name, Status: StatusError, Detail: path + " is not a directory"}
	}
	if !wantDir && info.IsDir() {
		return Check{Name: name, Status: StatusError, Detail: path + " is a directory"}
	}
	return Check{Name: name, Status: StatusOK, Detail: path}
}

func checkRuntimeDirectory(cfg Config) Check {
	dir := filepath.Join(cfg.Resources, "libmpv")
	info, err := os.Stat(dir)
	if err == nil && info.IsDir() {
		return Check{Name: "libmpv", Status: StatusOK, Detail: dir}
	}

	status := StatusError
	if !runtimeSupported(cfg.GOOS, cfg.GOARCH) {
		status = StatusWarn
	}
	detail := "missing " + dir
	if err != nil {
		detail = err.Error()
	}
	return Check{Name: "libmpv", Status: status, Detail: detail}
}

func checkSQLiteModule(cfg Config) Check {
	name := "Sqlitecore.dll"
	switch cfg.GOOS {
	case "darwin":
		name = "libSqlitecore.dylib"
	case "linux":
		name = "libSqlitecore.so"
	}

	path := filepath.Join(cfg.Resources, name)
	info, err := os.Stat(path)
	if err == nil && !info.IsDir() {
		return Check{Name: "sqlite-module", Status: StatusOK, Detail: path}
	}

	status := StatusError
	if !runtimeSupported(cfg.GOOS, cfg.GOARCH) {
		status = StatusWarn
	}
	detail := "missing " + path
	if err != nil {
		detail = err.Error()
	}
	return Check{Name: "sqlite-module", Status: status, Detail: detail}
}

func checkNotices(resources string) Check {
	required := []string{"LICENSE", "THIRD_PARTY_NOTICES.md", "licenses"}
	var missing []string
	for _, name := range required {
		if _, err := os.Stat(filepath.Join(resources, name)); err != nil {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return Check{Name: "notices", Status: StatusWarn, Detail: "missing " + strings.Join(missing, ", ")}
	}
	return Check{Name: "notices", Status: StatusOK, Detail: "present"}
}

func checkRuntimeManifest(resources string) Check {
	dir := filepath.Join(resources, "libmpv")
	manifest, err := mpvmanifest.Read(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Check{Name: "runtime-manifest", Status: StatusWarn, Detail: err.Error()}
		}
		return Check{Name: "runtime-manifest", Status: StatusError, Detail: err.Error()}
	}
	if err := manifest.Verify(dir); err != nil {
		return Check{Name: "runtime-manifest", Status: StatusError, Detail: err.Error()}
	}
	return Check{
		Name:   "runtime-manifest",
		Status: StatusOK,
		Detail: fmt.Sprintf("%d files verified", len(manifest.Files)),
	}
}

func checkPresentation(presentation string) Check {
	if presentation == "" {
		presentation = "unsupported"
	}
	if presentation == "unsupported" {
		return Check{
			Name:   "presentation",
			Status: StatusWarn,
			Detail: "video presentation is unsupported in this build; Play refuses instead of playing audio only",
		}
	}
	return Check{Name: "presentation", Status: StatusOK, Detail: presentation}
}

func checkStore(ctx context.Context, probe func(context.Context, string) error, path string) Check {
	storeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if err := probe(storeCtx, path); err != nil {
		return Check{Name: "storage", Status: StatusError, Detail: err.Error()}
	}
	return Check{Name: "storage", Status: StatusOK, Detail: path}
}

func checkRuntime(probe func() (RuntimeInfo, error)) Check {
	info, err := probe()
	if err != nil {
		return Check{Name: "runtime", Status: StatusError, Detail: err.Error()}
	}
	detail := fmt.Sprintf("%s, client API %d.%d", info.Library, info.ClientAPIMajor, info.ClientAPIMinor)
	return Check{Name: "runtime", Status: StatusOK, Detail: detail}
}

// RuntimeSupported reports whether this build can load the libmpv adapter.
func RuntimeSupported(goos, goarch string) bool {
	if goos == "darwin" {
		return goarch == "arm64"
	}
	return (goos == "windows" || goos == "linux") && goarch == "amd64"
}

func runtimeSupported(goos, goarch string) bool {
	return RuntimeSupported(goos, goarch)
}

func checkWindowsClosure(cfg Config) []Check {
	exe := cfg.Executable
	sqlite := filepath.Join(cfg.Resources, "Sqlitecore.dll")
	libmpv := filepath.Join(cfg.Resources, "libmpv", "libmpv-2.dll")

	var checks []Check
	for _, item := range []struct {
		name string
		path string
	}{
		{"windows-exe", exe},
		{"windows-sqlite", sqlite},
		{"windows-libmpv", libmpv},
	} {
		image, err := winpe.Inspect(item.path)
		if err != nil {
			checks = append(checks, Check{Name: item.name, Status: StatusError, Detail: err.Error()})
			continue
		}
		if image.Machine != winpe.MachineAMD64 {
			checks = append(checks, Check{
				Name:   item.name,
				Status: StatusError,
				Detail: fmt.Sprintf("machine %#x, want amd64", image.Machine),
			})
			continue
		}
		checks = append(checks, Check{Name: item.name, Status: StatusOK, Detail: "amd64"})
	}

	files, missing, err := winpe.Closure(exe, sqlite, libmpv)
	if err != nil {
		checks = append(checks, Check{Name: "dll-closure", Status: StatusError, Detail: err.Error()})
		return checks
	}
	if len(missing) > 0 {
		parts := make([]string, 0, len(missing))
		for _, item := range missing {
			parts = append(parts, item.Importer+" needs "+item.Library)
		}
		checks = append(checks, Check{Name: "dll-closure", Status: StatusError, Detail: strings.Join(parts, "; ")})
		return checks
	}
	checks = append(checks, Check{
		Name:   "dll-closure",
		Status: StatusOK,
		Detail: fmt.Sprintf("%d files", len(files)),
	})
	return checks
}
