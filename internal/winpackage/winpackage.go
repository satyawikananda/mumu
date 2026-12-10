// Package winpackage builds and verifies the Windows stage MyGo leaves in
// build/windows-amd64.
//
// The stage is the unit a user installs or extracts. These checks prove it is
// self-contained: amd64 PE images, a complete non-system DLL closure, the SQLite
// module, the pinned libmpv manifest, notices, and no build-only or secret
// files. The tool that runs them is tools/winpackage.
package winpackage

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"mumu/internal/winpe"
)

const (
	// Schema versions the JSON report.
	Schema = 1
	// ReportName is the machine-readable evidence file in the stage.
	ReportName = "windows-artifact.json"
	// ChecksumName is the sha256sum-format file in the stage.
	ChecksumName = "SHA256SUMS"
	// PortableMarker enables the portable data layout in a packaged app.
	PortableMarker = "portable"
	// RuntimeManifest is shipped inside libmpv and pins the runtime closure.
	RuntimeManifest = "runtime.json"
)

// Options selects the stage and the checks that apply to it.
type Options struct {
	Stage                string
	Version              string
	Executable           string
	RequireInstaller     bool
	RequireInstallScript bool
}

// Report is the evidence document written next to the artifacts.
type Report struct {
	Schema      int           `json:"schema"`
	Version     string        `json:"version"`
	Stage       string        `json:"stage"`
	GeneratedAt time.Time     `json:"generated_at"`
	Images      []Image       `json:"images"`
	Runtime     RuntimeReport `json:"runtime"`
	Portable    *Artifact     `json:"portable,omitempty"`
	Checks      []Check       `json:"checks"`
}

// Image is one PE file the verifier inspected.
type Image struct {
	Path      string `json:"path"`
	Bytes     int64  `json:"bytes"`
	SHA256    string `json:"sha256"`
	Machine   string `json:"machine"`
	Subsystem string `json:"subsystem,omitempty"`
}

// RuntimeReport records the libmpv manifest the app ships.
type RuntimeReport struct {
	Target   string            `json:"target"`
	Features map[string]string `json:"features"`
	Files    int               `json:"files"`
}

// Check is one named observation.
type Check struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// Check statuses.
const (
	StatusOK    = "ok"
	StatusWarn  = "warn"
	StatusError = "error"
)

// Failed reports whether any check is an error.
func (r Report) Failed() bool {
	for _, check := range r.Checks {
		if check.Status == StatusError {
			return true
		}
	}
	return false
}

// Verify inspects stage without modifying it.
func Verify(opts Options) (Report, error) {
	stage, err := cleanStage(opts.Stage)
	if err != nil {
		return Report{}, err
	}
	if opts.Executable == "" {
		opts.Executable = "Mumu.exe"
	}

	report := Report{
		Schema:      Schema,
		Version:     opts.Version,
		Stage:       stage,
		GeneratedAt: time.Now().UTC(),
	}

	files, err := walkFiles(stage)
	if err != nil {
		return Report{}, err
	}

	add := func(name, status, detail string) {
		report.Checks = append(report.Checks, Check{Name: name, Status: status, Detail: detail})
	}

	for _, name := range []string{opts.Executable, "Sqlitecore.dll", "LICENSE", "THIRD_PARTY_NOTICES.md", "icon.png"} {
		if info, err := os.Stat(filepath.Join(stage, name)); err != nil || info.IsDir() {
			add("required", StatusError, "missing "+name)
		} else {
			add("required", StatusOK, name)
		}
	}
	if info, err := os.Stat(filepath.Join(stage, "licenses")); err != nil || !info.IsDir() {
		add("licenses", StatusError, "missing licenses directory")
	} else {
		add("licenses", StatusOK, "licenses")
	}
	if info, err := os.Stat(filepath.Join(stage, "libmpv", "libmpv-2.dll")); err != nil || info.IsDir() {
		add("libmpv", StatusError, "missing libmpv/libmpv-2.dll")
	} else {
		add("libmpv", StatusOK, "libmpv/libmpv-2.dll")
	}

	installer, err := findInstaller(stage)
	if err != nil {
		return Report{}, err
	}
	if opts.RequireInstaller && installer == "" {
		add("installer", StatusError, "missing *-setup-*.exe")
	} else if installer == "" {
		add("installer", StatusWarn, "not present")
	} else if image, err := winpe.Inspect(installer); err != nil {
		add("installer", StatusError, err.Error())
	} else {
		if image.Machine != winpe.MachineI386 && image.Machine != winpe.MachineAMD64 {
			add("installer", StatusError, fmt.Sprintf("%s is machine %#x", filepath.Base(installer), image.Machine))
		} else {
			add("installer", StatusOK, filepath.Base(installer))
		}
		report.Images = append(report.Images, imageFrom(installer, image))
	}

	installScript := filepath.Join(stage, "install.ps1")
	if _, err := os.Stat(installScript); err != nil {
		status := StatusWarn
		if opts.RequireInstallScript {
			status = StatusError
		}
		add("install-script", status, "missing install.ps1")
	} else {
		add("install-script", StatusOK, "install.ps1")
	}

	for _, name := range files {
		rel, err := filepath.Rel(stage, name)
		if err != nil {
			return Report{}, err
		}
		if problem := forbidden(rel); problem != "" {
			add("forbidden", StatusError, problem)
		}
	}

	exe := filepath.Join(stage, opts.Executable)
	if info, err := winpe.Inspect(exe); err == nil {
		switch {
		case info.Machine != winpe.MachineAMD64:
			add("exe-arch", StatusError, fmt.Sprintf("%s is machine %#x", opts.Executable, info.Machine))
		case info.Subsystem != winpe.SubsystemGUI:
			add("exe-arch", StatusError, fmt.Sprintf("%s subsystem %d, want GUI", opts.Executable, info.Subsystem))
		default:
			add("exe-arch", StatusOK, "amd64 GUI")
		}
		report.Images = append(report.Images, imageFrom(exe, info))
	} else {
		add("exe-arch", StatusError, err.Error())
	}

	sqlite := filepath.Join(stage, "Sqlitecore.dll")
	if info, err := winpe.Inspect(sqlite); err == nil {
		if info.Machine != winpe.MachineAMD64 {
			add("sqlite-arch", StatusError, fmt.Sprintf("Sqlitecore.dll is machine %#x", info.Machine))
		} else {
			add("sqlite-arch", StatusOK, "amd64")
		}
		report.Images = append(report.Images, imageFrom(sqlite, info))
	} else {
		add("sqlite-arch", StatusError, err.Error())
	}

	runtimeDir := filepath.Join(stage, "libmpv")
	runtimeFiles, err := filepath.Glob(filepath.Join(runtimeDir, "*.dll"))
	if err != nil {
		return Report{}, err
	}
	for _, name := range runtimeFiles {
		info, err := winpe.Inspect(name)
		if err != nil {
			add("runtime-arch", StatusError, err.Error())
			continue
		}
		if info.Machine != winpe.MachineAMD64 {
			add("runtime-arch", StatusError, fmt.Sprintf("%s is machine %#x", filepath.Base(name), info.Machine))
			continue
		}
		report.Images = append(report.Images, imageFrom(name, info))
	}
	if len(runtimeFiles) > 0 {
		add("runtime-arch", StatusOK, fmt.Sprintf("%d DLLs", len(runtimeFiles)))
	}

	manifest, manifestCheck, err := verifyRuntimeManifest(runtimeDir)
	if err != nil {
		return Report{}, err
	}
	report.Runtime = manifest
	add("runtime-manifest", manifestCheck.Status, manifestCheck.Detail)

	entries := []string{exe, sqlite, filepath.Join(runtimeDir, "libmpv-2.dll")}
	if allExist(entries) {
		files, missing, err := winpe.Closure(entries...)
		switch {
		case err != nil:
			add("dll-closure", StatusError, err.Error())
		case len(missing) > 0:
			parts := make([]string, 0, len(missing))
			for _, item := range missing {
				parts = append(parts, item.Importer+" needs "+item.Library)
			}
			add("dll-closure", StatusError, strings.Join(parts, "; "))
		default:
			add("dll-closure", StatusOK, fmt.Sprintf("%d files", len(files)))
		}
	}

	sort.Slice(report.Images, func(i, j int) bool {
		return report.Images[i].Path < report.Images[j].Path
	})
	sort.SliceStable(report.Checks, func(i, j int) bool {
		return report.Checks[i].Name < report.Checks[j].Name
	})

	return report, nil
}

// PortableName is the release archive name for a version.
func PortableName(version string) string {
	return fmt.Sprintf("mumu-%s-windows-amd64-portable.zip", version)
}

// BuildPortable archives the installable app as Mumu/ plus the portable marker.
// It excludes the installer, update bookkeeping and packaging evidence.
func BuildPortable(stage, out string) (Artifact, error) {
	if strings.TrimSpace(out) == "" {
		return Artifact{}, errors.New("winpackage: empty portable output")
	}
	return buildPortable(stage, out)
}

// Artifact describes a produced file.
type Artifact struct {
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

func buildPortable(stage, out string) (Artifact, error) {
	stage, err := cleanStage(stage)
	if err != nil {
		return Artifact{}, err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return Artifact{}, fmt.Errorf("create portable directory: %w", err)
	}

	type entry struct {
		path string
		name string
		dir  bool
	}
	var entries []entry
	err = filepath.WalkDir(stage, func(path string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == stage {
			return nil
		}
		rel, err := filepath.Rel(stage, path)
		if err != nil {
			return err
		}
		if item.IsDir() {
			if skipPortable(rel, true) {
				return filepath.SkipDir
			}
			entries = append(entries, entry{path: path, name: filepath.ToSlash(rel), dir: true})
			return nil
		}
		if item.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("portable stage holds a symlink: %s", rel)
		}
		if skipPortable(rel, false) {
			return nil
		}
		entries = append(entries, entry{path: path, name: filepath.ToSlash(rel)})
		return nil
	})
	if err != nil {
		return Artifact{}, err
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })

	file, err := os.CreateTemp(filepath.Dir(out), ".portable-*.zip")
	if err != nil {
		return Artifact{}, fmt.Errorf("create portable archive: %w", err)
	}
	temp := file.Name()
	defer func() { _ = os.Remove(temp) }()
	defer func() { _ = file.Close() }()

	archive := zip.NewWriter(file)
	fixed := time.Unix(0, 0).UTC()
	for _, item := range entries {
		name := "Mumu/" + item.name
		header := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: fixed}
		if item.dir {
			header.Name += "/"
			header.Method = zip.Store
			if _, err := archive.CreateHeader(header); err != nil {
				return Artifact{}, fmt.Errorf("add directory %s: %w", item.name, err)
			}
			continue
		}
		mode := fs.FileMode(0o644)
		if strings.HasSuffix(strings.ToLower(item.name), ".exe") {
			mode = 0o755
		}
		header.SetMode(mode)
		entryWriter, err := archive.CreateHeader(header)
		if err != nil {
			return Artifact{}, fmt.Errorf("add %s: %w", item.name, err)
		}
		source, err := os.Open(item.path)
		if err != nil {
			return Artifact{}, err
		}
		_, copyErr := io.Copy(entryWriter, source)
		closeErr := source.Close()
		if copyErr != nil {
			return Artifact{}, fmt.Errorf("copy %s: %w", item.name, copyErr)
		}
		if closeErr != nil {
			return Artifact{}, closeErr
		}
	}

	marker := &zip.FileHeader{Name: "Mumu/" + PortableMarker, Method: zip.Store, Modified: fixed}
	marker.SetMode(0o644)
	if _, err := archive.CreateHeader(marker); err != nil {
		return Artifact{}, fmt.Errorf("add portable marker: %w", err)
	}
	if err := archive.Close(); err != nil {
		return Artifact{}, fmt.Errorf("close portable archive: %w", err)
	}

	if err := file.Close(); err != nil {
		return Artifact{}, fmt.Errorf("close portable file: %w", err)
	}
	if err := os.Remove(out); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Artifact{}, fmt.Errorf("replace portable archive: %w", err)
	}
	if err := os.Rename(temp, out); err != nil {
		return Artifact{}, fmt.Errorf("publish portable archive: %w", err)
	}

	info, err := os.Stat(out)
	if err != nil {
		return Artifact{}, err
	}
	sum, err := winpe.SHA256(out)
	if err != nil {
		return Artifact{}, err
	}
	return Artifact{Path: out, Bytes: info.Size(), SHA256: sum}, nil
}

// WriteChecksums writes SHA256SUMS for names relative to stage, sorted.
func WriteChecksums(stage string, names ...string) (string, error) {
	stage, err := cleanStage(stage)
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", errors.New("winpackage: no checksum entries")
	}

	type line struct {
		name string
		sum  string
	}
	lines := make([]line, 0, len(names))
	for _, name := range names {
		rel, err := filepath.Rel(stage, filepath.Join(stage, name))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("checksum path %q escapes the stage", name)
		}
		sum, err := winpe.SHA256(filepath.Join(stage, rel))
		if err != nil {
			return "", err
		}
		lines = append(lines, line{name: filepath.ToSlash(rel), sum: sum})
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].name < lines[j].name })

	var builder strings.Builder
	for _, item := range lines {
		fmt.Fprintf(&builder, "%s  %s\n", item.sum, item.name)
	}

	path := filepath.Join(stage, ChecksumName)
	if err := os.WriteFile(path, []byte(builder.String()), 0o644); err != nil {
		return "", fmt.Errorf("write checksums: %w", err)
	}
	return path, nil
}

// WriteReport writes the verification report into the stage.
func WriteReport(stage string, report Report) (string, error) {
	stage, err := cleanStage(stage)
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode report: %w", err)
	}
	data = append(data, '\n')
	path := filepath.Join(stage, ReportName)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("write report: %w", err)
	}
	return path, nil
}

// FindInstaller returns the single *-setup-*.exe in stage.
func FindInstaller(stage string) (string, error) {
	stage, err := cleanStage(stage)
	if err != nil {
		return "", err
	}
	return findInstaller(stage)
}

func findInstaller(stage string) (string, error) {
	matches, err := filepath.Glob(filepath.Join(stage, "*-setup-*.exe"))
	if err != nil {
		return "", err
	}
	switch len(matches) {
	case 0:
		return "", nil
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("winpackage: more than one installer in %s", stage)
	}
}

func runtimeManifestFailure(detail string) (RuntimeReport, Check, error) {
	return RuntimeReport{}, Check{Name: "runtime-manifest", Status: StatusError, Detail: detail}, nil
}

func verifyRuntimeManifest(runtimeDir string) (RuntimeReport, Check, error) {
	path := filepath.Join(runtimeDir, RuntimeManifest)
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		return runtimeManifestFailure(readErr.Error())
	}

	var document struct {
		Schema   int            `json:"schema"`
		Target   string         `json:"target"`
		Features map[string]any `json:"features"`
		Files    []struct {
			Name   string `json:"name"`
			SHA256 string `json:"sha256"`
		} `json:"files"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return runtimeManifestFailure(err.Error())
	}
	if document.Schema != 1 {
		return RuntimeReport{}, Check{Name: "runtime-manifest", Status: StatusError, Detail: fmt.Sprintf("schema %d", document.Schema)}, nil
	}
	if document.Target != "windows/amd64" {
		return RuntimeReport{}, Check{Name: "runtime-manifest", Status: StatusError, Detail: "target " + document.Target}, nil
	}

	features := map[string]string{}
	for key, value := range document.Features {
		features[key] = fmt.Sprint(value)
	}
	if features["tls"] != "schannel" {
		return RuntimeReport{}, Check{Name: "runtime-manifest", Status: StatusError, Detail: "tls is not schannel"}, nil
	}
	if features["subtitles"] != "directwrite" {
		return RuntimeReport{}, Check{Name: "runtime-manifest", Status: StatusError, Detail: "subtitles are not directwrite"}, nil
	}
	if features["gpl"] != "false" {
		return RuntimeReport{}, Check{Name: "runtime-manifest", Status: StatusError, Detail: "runtime is not LGPL-only"}, nil
	}
	if len(document.Files) == 0 {
		return RuntimeReport{}, Check{Name: "runtime-manifest", Status: StatusError, Detail: "no runtime files"}, nil
	}

	listed := map[string]bool{}
	for _, file := range document.Files {
		if file.Name == "" || filepath.Base(file.Name) != file.Name {
			return RuntimeReport{}, Check{Name: "runtime-manifest", Status: StatusError, Detail: "unsafe runtime name " + file.Name}, nil
		}
		listed[file.Name] = true
		sum, hashErr := winpe.SHA256(filepath.Join(runtimeDir, file.Name))
		if hashErr != nil {
			return runtimeManifestFailure(hashErr.Error())
		}
		if !strings.EqualFold(sum, file.SHA256) {
			return RuntimeReport{}, Check{Name: "runtime-manifest", Status: StatusError, Detail: "hash mismatch for " + file.Name}, nil
		}
	}

	dlls, err := filepath.Glob(filepath.Join(runtimeDir, "*.dll"))
	if err != nil {
		return RuntimeReport{}, Check{}, err
	}
	for _, dll := range dlls {
		if !listed[filepath.Base(dll)] {
			return RuntimeReport{}, Check{Name: "runtime-manifest", Status: StatusError, Detail: "unlisted runtime DLL " + filepath.Base(dll)}, nil
		}
	}

	return RuntimeReport{
		Target:   document.Target,
		Features: features,
		Files:    len(document.Files),
	}, Check{Name: "runtime-manifest", Status: StatusOK, Detail: fmt.Sprintf("%d files", len(document.Files))}, nil
}

func walkFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if item.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("stage holds a symlink: %s", path)
		}
		if !item.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	return files, err
}

func forbidden(rel string) string {
	rel = filepath.ToSlash(rel)
	base := filepath.Base(rel)
	ext := strings.ToLower(filepath.Ext(rel))

	switch ext {
	case ".html", ".htm", ".js", ".jsx", ".ts", ".tsx", ".css",
		".a", ".lib", ".pdb", ".exp", ".ilk", ".obj",
		".pfx", ".p12", ".pem", ".key":
		return rel
	}
	switch base {
	case "package.json", ".env":
		return rel
	}
	if ext == ".log" {
		return rel
	}
	if ext == ".dll" && !strings.Contains(rel, "/") && base != "Sqlitecore.dll" {
		return rel
	}
	if ext == ".exe" && !strings.Contains(rel, "/") && base != "Mumu.exe" &&
		!strings.Contains(base, "-setup-") {
		return rel
	}
	return ""
}

func skipPortable(rel string, dir bool) bool {
	rel = filepath.ToSlash(rel)
	base := filepath.Base(rel)
	if dir {
		switch base {
		case ".git", "include":
			return true
		}
		return false
	}
	switch {
	case base == ".mygo-files",
		base == ReportName,
		base == ChecksumName,
		base == PortableMarker,
		base == "install-evidence.json",
		base == "diagnostics.json",
		base == "Uninstall.exe":
		return true
	case strings.Contains(base, "-setup-"):
		return true
	case base == "install.ps1":
		return true
	case strings.HasSuffix(base, ".zip"),
		strings.HasSuffix(base, ".tar.gz"):
		return true
	}
	return false
}

func allExist(paths []string) bool {
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			return false
		}
	}
	return true
}

func imageFrom(path string, info winpe.Image) Image {
	rel := filepath.Base(path)
	if parent := filepath.Base(filepath.Dir(path)); parent == "libmpv" {
		rel = "libmpv/" + rel
	}
	fileInfo, _ := os.Stat(path)
	size := int64(0)
	if fileInfo != nil {
		size = fileInfo.Size()
	}
	sum, _ := winpe.SHA256(path)
	image := Image{
		Path:    filepath.ToSlash(rel),
		Bytes:   size,
		SHA256:  sum,
		Machine: "unknown",
	}
	switch info.Machine {
	case winpe.MachineAMD64:
		image.Machine = "amd64"
	case winpe.MachineI386:
		image.Machine = "i386"
	}
	switch info.Subsystem {
	case winpe.SubsystemGUI:
		image.Subsystem = "gui"
	case winpe.SubsystemConsole:
		image.Subsystem = "console"
	}
	return image
}

func cleanStage(stage string) (string, error) {
	if strings.TrimSpace(stage) == "" {
		return "", errors.New("winpackage: empty stage")
	}
	abs, err := filepath.Abs(stage)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("stage: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("stage %s is not a directory", abs)
	}
	return abs, nil
}
