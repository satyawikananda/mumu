package winpackage

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForbidden(t *testing.T) {
	for _, name := range []string{
		"index.html",
		"assets/app.js",
		"package.json",
		"lib/libfoo.a",
		"certs/signing.pfx",
		"debug.log",
		"stray.dll",
		"helper.exe",
	} {
		if forbidden(name) == "" {
			t.Errorf("forbidden(%q) allowed the file", name)
		}
	}
	for _, name := range []string{
		"Mumu.exe",
		"Sqlitecore.dll",
		"libmpv/libmpv-2.dll",
		"licenses/FFmpeg-LGPL-2.1.txt",
		"mumu-setup-0.1.0-amd64.exe",
	} {
		if got := forbidden(name); got != "" {
			t.Errorf("forbidden(%q) = %q, want allowed", name, got)
		}
	}
}

func TestBuildPortableLayoutAndDeterminism(t *testing.T) {
	stage := t.TempDir()
	writeFile(t, stage, "Mumu.exe", "exe")
	writeFile(t, stage, "Sqlitecore.dll", "sqlite")
	writeFile(t, stage, "libmpv/libmpv-2.dll", "mpv")
	writeFile(t, stage, "libmpv/runtime.json", "{}")
	writeFile(t, stage, "licenses/MPV.txt", "license")
	writeFile(t, stage, "THIRD_PARTY_NOTICES.md", "notices")
	writeFile(t, stage, ".mygo-files", "Mumu.exe")
	writeFile(t, stage, "mumu-setup-0.1.0-amd64.exe", "setup")
	writeFile(t, stage, "windows-artifact.json", "{}")
	writeFile(t, stage, "SHA256SUMS", "sums")
	writeFile(t, stage, "install.ps1", "script")
	writeFile(t, stage, "install-evidence.json", "{}")
	writeFile(t, stage, "diagnostics.json", "{}")
	writeFile(t, stage, "old-runtime.zip", "zip")

	out := filepath.Join(t.TempDir(), "mumu-portable.zip")
	first, err := BuildPortable(stage, out)
	if err != nil {
		t.Fatalf("BuildPortable: %v", err)
	}
	second, err := BuildPortable(stage, out)
	if err != nil {
		t.Fatalf("BuildPortable second: %v", err)
	}
	if first.SHA256 != second.SHA256 {
		t.Fatalf("portable hashes differ: %s vs %s", first.SHA256, second.SHA256)
	}

	reader, err := zip.OpenReader(out)
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	defer func() { _ = reader.Close() }()

	names := map[string]bool{}
	for _, file := range reader.File {
		names[file.Name] = true
	}
	for _, want := range []string{
		"Mumu/Mumu.exe",
		"Mumu/libmpv/libmpv-2.dll",
		"Mumu/libmpv/runtime.json",
		"Mumu/licenses/MPV.txt",
		"Mumu/portable",
	} {
		if !names[want] {
			t.Errorf("portable archive misses %s", want)
		}
	}
	for _, unwanted := range []string{
		"Mumu/mumu-setup-0.1.0-amd64.exe",
		"Mumu/.mygo-files",
		"Mumu/windows-artifact.json",
		"Mumu/SHA256SUMS",
		"Mumu/install.ps1",
		"Mumu/install-evidence.json",
		"Mumu/diagnostics.json",
		"Mumu/old-runtime.zip",
	} {
		if names[unwanted] {
			t.Errorf("portable archive holds %s", unwanted)
		}
	}
}

func TestWriteChecksums(t *testing.T) {
	stage := t.TempDir()
	writeFile(t, stage, "b.txt", "b")
	writeFile(t, stage, "a.txt", "a")

	path, err := WriteChecksums(stage, "b.txt", "a.txt")
	if err != nil {
		t.Fatalf("WriteChecksums: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || !strings.HasSuffix(lines[0], "  a.txt") || !strings.HasSuffix(lines[1], "  b.txt") {
		t.Fatalf("SHA256SUMS = %q", data)
	}
}

func TestWriteChecksumsRejectsEscape(t *testing.T) {
	stage := t.TempDir()
	if _, err := WriteChecksums(stage, "../outside"); err == nil {
		t.Fatal("WriteChecksums accepted a path outside the stage")
	}
}

func TestFindInstaller(t *testing.T) {
	stage := t.TempDir()
	got, err := FindInstaller(stage)
	if err != nil || got != "" {
		t.Fatalf("FindInstaller empty = %q, %v", got, err)
	}
	path := writeFile(t, stage, "mumu-setup-0.1.0-amd64.exe", "setup")
	got, err = FindInstaller(stage)
	if err != nil || got != path {
		t.Fatalf("FindInstaller = %q, %v; want %q", got, err, path)
	}
}

func writeFile(t *testing.T, root, name, body string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}
