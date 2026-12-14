package mpvmanifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerify(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "libmpv.so.2")
	if err := os.WriteFile(path, []byte("runtime bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum, err := SHA256(path)
	if err != nil {
		t.Fatalf("SHA256: %v", err)
	}
	valid := Manifest{
		Schema: 1,
		Files:  []File{{Name: "libmpv.so.2", Bytes: int64(len("runtime bytes")), SHA256: sum}},
	}

	tests := []struct {
		name     string
		manifest Manifest
		mutate   func()
		want     string
	}{
		{name: "valid", manifest: valid},
		{
			name:     "empty",
			manifest: Manifest{Schema: 1},
			want:     "pins no files",
		},
		{
			name:     "wrong hash",
			manifest: manifestWith(valid, func(file *File) { file.SHA256 = strings.Repeat("0", 64) }),
			want:     "sha256",
		},
		{
			name:     "wrong size",
			manifest: manifestWith(valid, func(file *File) { file.Bytes++ }),
			want:     "manifest says",
		},
		{
			name:     "path",
			manifest: manifestWith(valid, func(file *File) { file.Name = "../libmpv.so.2" }),
			want:     "not a plain name",
		},
		{
			name: "duplicate",
			manifest: Manifest{Schema: 1, Files: []File{
				{Name: "libmpv.so.2", Bytes: int64(len("runtime bytes")), SHA256: sum},
				{Name: "libmpv.so.2", Bytes: int64(len("runtime bytes")), SHA256: sum},
			}},
			want: "twice",
		},
		{
			name:     "missing file",
			manifest: manifestWith(valid, func(file *File) { file.Name = "missing.so.2" }),
			want:     "missing.so.2",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := test.manifest.Verify(dir)
			if test.want == "" {
				if err != nil {
					t.Fatalf("Verify: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Verify error = %v, want %q", err, test.want)
			}
		})
	}
}

func manifestWith(base Manifest, mutate func(*File)) Manifest {
	files := append([]File(nil), base.Files...)
	mutate(&files[0])
	base.Files = files
	return base
}

func TestVerifyRejectsSymlink(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "real.so.2")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "libmpv.so.2")); err != nil {
		t.Skipf("symlink is unavailable: %v", err)
	}
	sum, err := SHA256(target)
	if err != nil {
		t.Fatal(err)
	}

	manifest := Manifest{Schema: 1, Files: []File{{Name: "libmpv.so.2", Bytes: 1, SHA256: sum}}}
	if err := manifest.Verify(dir); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("Verify error = %v, want a symlink error", err)
	}
}

func TestReadRejectsMalformed(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, Name), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(dir); err == nil {
		t.Fatal("Read accepted malformed JSON")
	}

	if _, err := Read(t.TempDir()); err == nil {
		t.Fatal("Read accepted a missing manifest")
	}
}

func TestFeatureMap(t *testing.T) {
	t.Parallel()

	manifest := Manifest{Features: Features{
		TLS: "openssl", Subtitles: "fontconfig", Audio: "alsa,pulse", Video: "software",
		GLIBC: "2.35",
	}}
	features := manifest.FeatureMap()
	for key, want := range map[string]any{
		"tls":       "openssl",
		"subtitles": "fontconfig",
		"audio":     "alsa,pulse",
		"video":     "software",
		"glibc":     "2.35",
		"gpl":       false,
	} {
		if got := features[key]; got != want {
			t.Errorf("FeatureMap()[%q] = %v, want %v", key, got, want)
		}
	}
	if _, ok := features["glibcxx"]; ok {
		t.Errorf("FeatureMap kept an empty glibcxx: %v", features)
	}
}

func TestSHA256(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := SHA256(path)
	if err != nil {
		t.Fatalf("SHA256: %v", err)
	}
	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got != want {
		t.Fatalf("SHA256 = %s, want %s", got, want)
	}
}
