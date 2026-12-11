// Package linpackage verifies the Linux stage MyGo leaves in
// build/linux-amd64.
//
// The stage is what the Debian, RPM and Arch packages install in /opt, and
// what the tarball's install.sh copies. These checks prove it is
// self-contained: x86-64 ELF images, a pinned libmpv closure that resolves
// beside itself, the SQLite module, no dependency newer than the documented
// glibc baseline, desktop integration, notices, and no build-only or secret
// files. The tool that runs them is tools/linpackage.
package linpackage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"mumu/internal/mpvmanifest"
)

const (
	// Schema versions the JSON report.
	Schema = 1
	// ReportName is the machine-readable evidence file in the stage.
	ReportName = "linux-artifact.json"
	// ChecksumName is the sha256sum-format file in the stage.
	ChecksumName = "SHA256SUMS"
	// RuntimeDir holds the bundled libmpv closure beside the executable.
	RuntimeDir = "libmpv"
	// RuntimeManifest pins the runtime files and features.
	RuntimeManifest = mpvmanifest.Name
	// RuntimeLibrary is the file the Go loader opens first.
	RuntimeLibrary = "libmpv.so.2"
)

// Check statuses.
const (
	StatusOK    = "ok"
	StatusWarn  = "warn"
	StatusError = "error"
)

// Options selects the stage and the checks that apply to it.
type Options struct {
	Stage      string
	Version    string
	Executable string
	// Config is the path of mygo.json. When set, the verifier proves that the
	// runtime's system dependencies are declared and that linux.webview is
	// false.
	Config string
}

// Report is the evidence document written next to the artifacts.
type Report struct {
	Schema      int           `json:"schema"`
	Version     string        `json:"version"`
	Stage       string        `json:"stage"`
	GeneratedAt time.Time     `json:"generated_at"`
	Images      []Image       `json:"images"`
	Runtime     RuntimeReport `json:"runtime"`
	Packages    []string      `json:"packages,omitempty"`
	Checks      []Check       `json:"checks"`
}

// Image is one ELF file the verifier inspected.
type Image struct {
	Path     string            `json:"path"`
	Bytes    int64             `json:"bytes"`
	SHA256   string            `json:"sha256"`
	Class    string            `json:"class"`
	Machine  string            `json:"machine"`
	Type     string            `json:"type"`
	SONAME   string            `json:"soname,omitempty"`
	Needed   []string          `json:"needed,omitempty"`
	RunPath  []string          `json:"runpath,omitempty"`
	Versions map[string]string `json:"versions,omitempty"`
}

// RuntimeReport records the libmpv manifest the app ships.
type RuntimeReport struct {
	Target   string         `json:"target"`
	Files    int            `json:"files"`
	Bytes    int64          `json:"bytes"`
	Features map[string]any `json:"features"`
}

// Check is one named observation.
type Check struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// Failed reports whether any check is an error.
func (r Report) Failed() bool {
	return slices.ContainsFunc(r.Checks, func(check Check) bool {
		return check.Status == StatusError
	})
}

// stage is the walked stage and the compile-time facts about it.
type stage struct {
	root       string
	executable string
	files      []stagedFile
	config     *config
}

type stagedFile struct {
	rel  string
	abs  string
	info fs.FileInfo
}

// Verify inspects the stage without modifying it.
func Verify(opts Options) (Report, error) {
	if opts.Executable == "" {
		opts.Executable = "mumu"
	}
	executable, err := cleanName(opts.Executable)
	if err != nil {
		return Report{}, err
	}

	root, err := cleanStage(opts.Stage)
	if err != nil {
		return Report{}, err
	}

	walked, err := walkStage(root)
	if err != nil {
		return Report{}, err
	}

	cfg, err := loadConfig(opts.Config)
	if err != nil {
		return Report{}, err
	}

	s := stage{root: root, executable: executable, files: walked, config: cfg}
	report := Report{
		Schema:      Schema,
		Version:     opts.Version,
		Stage:       root,
		GeneratedAt: time.Now().UTC(),
	}

	appCheck, appImages := s.checkExecutable()
	report.Checks = append(report.Checks, appCheck)
	report.Images = append(report.Images, appImages...)

	sqliteCheck, sqliteImages := s.checkSQLite()
	report.Checks = append(report.Checks, sqliteCheck)
	report.Images = append(report.Images, sqliteImages...)

	runtimeReport, runtimeChecks, runtimeImages, bundled := s.checkRuntime()
	report.Runtime = runtimeReport
	report.Checks = append(report.Checks, runtimeChecks...)
	report.Images = append(report.Images, runtimeImages...)

	report.Checks = append(report.Checks, s.checkClosure(report.Images, bundled)...)
	report.Checks = append(report.Checks, checkVersions(report.Images, runtimeReport)...)
	report.Checks = append(report.Checks, s.checkDependencies(report.Images, bundled)...)

	layoutChecks, packages := s.checkLayout(opts.Version)
	report.Checks = append(report.Checks, layoutChecks...)
	report.Packages = packages

	report.Images = sortedImages(report.Images)

	return report, nil
}

// cleanStage returns the absolute stage directory.
func cleanStage(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("linpackage: stage is not configured")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve stage: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("inspect stage %s: %w", abs, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("linpackage: stage %s is not a directory", abs)
	}
	return abs, nil
}

// cleanName keeps the executable an entry of the stage, never a path.
func cleanName(name string) (string, error) {
	if name == "" || name != filepath.Base(name) || name == "." || name == ".." {
		return "", fmt.Errorf("linpackage: executable %q is not a plain file name", name)
	}
	return name, nil
}

func walkStage(root string) ([]stagedFile, error) {
	var files []stagedFile
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files = append(files, stagedFile{
			rel:  filepath.ToSlash(rel),
			abs:  path,
			info: info,
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk stage: %w", err)
	}
	slices.SortFunc(files, func(a, b stagedFile) int {
		return strings.Compare(a.rel, b.rel)
	})
	return files, nil
}

// join returns the absolute path of rel, which must stay inside the stage.
func (s stage) join(rel string) (string, error) {
	return within(s.root, rel)
}

func (s stage) has(rel string) bool {
	for _, file := range s.files {
		if file.rel == rel {
			return true
		}
	}
	return false
}

func (s stage) file(rel string) (stagedFile, bool) {
	index := slices.IndexFunc(s.files, func(file stagedFile) bool {
		return file.rel == rel
	})
	if index < 0 {
		return stagedFile{}, false
	}
	return s.files[index], true
}

func sortedImages(images []Image) []Image {
	slices.SortFunc(images, func(a, b Image) int {
		return strings.Compare(a.Path, b.Path)
	})
	return images
}

func ok(name, detail string) Check {
	return Check{Name: name, Status: StatusOK, Detail: detail}
}

func warn(name, detail string) Check {
	return Check{Name: name, Status: StatusWarn, Detail: detail}
}

func failed(name string, err error) Check {
	return Check{Name: name, Status: StatusError, Detail: err.Error()}
}

func errorf(name, format string, args ...any) Check {
	return Check{Name: name, Status: StatusError, Detail: fmt.Sprintf(format, args...)}
}
