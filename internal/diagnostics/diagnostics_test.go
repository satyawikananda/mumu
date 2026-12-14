package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"mumu/internal/mpvmanifest"
)

func TestCollectHealthyDarwin(t *testing.T) {
	root := t.TempDir()
	resources := filepath.Join(root, "Resources")
	if err := os.MkdirAll(filepath.Join(resources, "libmpv"), 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	for _, name := range []string{"libmpv/libmpv.2.dylib", "libSqlitecore.dylib"} {
		if err := os.WriteFile(filepath.Join(resources, name), []byte("x"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
	for _, name := range []string{"LICENSE", "THIRD_PARTY_NOTICES.md"} {
		if err := os.WriteFile(filepath.Join(resources, name), []byte("x"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
	if err := os.MkdirAll(filepath.Join(resources, "licenses"), 0o700); err != nil {
		t.Fatalf("MkdirAll licenses: %v", err)
	}

	exe := filepath.Join(root, "mumu")
	if err := os.WriteFile(exe, []byte("x"), 0o700); err != nil {
		t.Fatalf("WriteFile exe: %v", err)
	}
	userData := filepath.Join(root, "data")
	if err := os.MkdirAll(userData, 0o700); err != nil {
		t.Fatalf("MkdirAll data: %v", err)
	}

	report := Collect(context.Background(), Config{
		Version:      "0.1.0",
		GOOS:         "darwin",
		GOARCH:       "arm64",
		Executable:   exe,
		Resources:    resources,
		UserData:     userData,
		Logs:         filepath.Join(userData, "logs"),
		Presentation: "native",
		ProbeRuntime: func() (RuntimeInfo, error) {
			return RuntimeInfo{Library: "libmpv.2.dylib", ClientAPIMajor: 2, ClientAPIMinor: 6}, nil
		},
		ProbeStore: func(context.Context, string) error { return nil },
	})

	if code := ExitCode(report); code != 0 {
		t.Fatalf("ExitCode = %d, checks = %+v", code, report.Checks)
	}
	if report.Paths.Store != filepath.Join(userData, "mumu.db") {
		t.Fatalf("Store path = %q", report.Paths.Store)
	}
}

func TestCollectMissingRuntime(t *testing.T) {
	report := Collect(context.Background(), Config{
		Version:      "0.1.0",
		GOOS:         "darwin",
		GOARCH:       "arm64",
		Presentation: "unsupported",
		ProbeRuntime: func() (RuntimeInfo, error) {
			return RuntimeInfo{}, errors.New("libmpv runtime not found")
		},
	})

	if code := ExitCode(report); code != 4 {
		t.Fatalf("ExitCode = %d, want 4", code)
	}
}

func TestExitCodeStorageWins(t *testing.T) {
	report := Report{Checks: []Check{
		{Name: "resources", Status: StatusError},
		{Name: "storage", Status: StatusError},
	}}
	if code := ExitCode(report); code != 3 {
		t.Fatalf("ExitCode = %d, want 3", code)
	}
}

func TestExitCodeRuntime(t *testing.T) {
	report := Report{Checks: []Check{{Name: "runtime", Status: StatusError}}}
	if code := ExitCode(report); code != 4 {
		t.Fatalf("ExitCode = %d, want 4", code)
	}
}

func TestCollectUnsupportedPresentationIsWarning(t *testing.T) {
	report := Collect(context.Background(), Config{
		GOOS:         "darwin",
		GOARCH:       "amd64",
		Presentation: "unsupported",
	})
	check := findCheck(t, report, "presentation")
	if check.Status != StatusWarn {
		t.Fatalf("presentation status = %q, want warn", check.Status)
	}
}

func TestWriteJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "diagnostics.json")
	report := Report{Schema: Schema, App: App{Version: "0.1.0"}}
	if err := Write(path, report); err != nil {
		t.Fatalf("Write: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var got Report
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.Schema != Schema || got.App.Version != "0.1.0" {
		t.Fatalf("report = %+v", got)
	}

	if err := Write(path, report); err != nil {
		t.Fatalf("Write second time: %v", err)
	}
}

func TestWriteRejectsEmptyPath(t *testing.T) {
	if err := Write("", Report{}); err == nil {
		t.Fatal("Write accepted an empty path")
	}
}

func findCheck(t *testing.T, report Report, name string) Check {
	t.Helper()
	for _, check := range report.Checks {
		if check.Name == name {
			return check
		}
	}
	t.Fatalf("check %q not found: %+v", name, report.Checks)
	return Check{}
}

func TestRuntimeManifest(t *testing.T) {
	resources := t.TempDir()
	dir := filepath.Join(resources, "libmpv")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	missing := checkRuntimeManifest(resources)
	if missing.Name != "runtime-manifest" || missing.Status != StatusWarn {
		t.Fatalf("missing manifest = %+v, want a warning", missing)
	}

	if err := os.WriteFile(filepath.Join(dir, "runtime.json"), []byte("{}"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if invalid := checkRuntimeManifest(resources); invalid.Status != StatusError {
		t.Fatalf("empty manifest = %+v, want an error", invalid)
	}

	library := filepath.Join(dir, "libmpv.so.2")
	if err := os.WriteFile(library, []byte("runtime bytes"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	sum, err := mpvmanifest.SHA256(library)
	if err != nil {
		t.Fatalf("SHA256: %v", err)
	}
	manifest := mpvmanifest.Manifest{
		Schema: 1,
		Target: "linux/amd64",
		Features: mpvmanifest.Features{
			Video: "software",
			GLIBC: "2.35",
		},
		Files: []mpvmanifest.File{{
			Name:   "libmpv.so.2",
			Bytes:  int64(len("runtime bytes")),
			SHA256: sum,
		}},
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "runtime.json"), data, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	present := checkRuntimeManifest(resources)
	if present.Status != StatusOK {
		t.Fatalf("present manifest = %+v, want ok", present)
	}

	if err := os.WriteFile(library, []byte("tampered byte"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if tampered := checkRuntimeManifest(resources); tampered.Status != StatusError {
		t.Fatalf("tampered runtime = %+v, want an error", tampered)
	}
}
