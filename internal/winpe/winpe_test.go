package winpe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsSystemLibrary(t *testing.T) {
	for _, name := range []string{
		"KERNEL32.dll",
		"api-ms-win-core-file-l1-1-0.dll",
		"EXT-MS-WIN-RTCORE-NTUSER-WINDOW-L1-1-0.dll",
		"ucrtbase.dll",
		`C:\Windows\System32\user32.dll`,
	} {
		if !IsSystemLibrary(name) {
			t.Errorf("IsSystemLibrary(%q) = false, want true", name)
		}
	}
	for _, name := range []string{
		"libmpv-2.dll",
		"libgcc_s_seh-1.dll",
		"Sqlitecore.dll",
		"vcruntime140.dll",
		"",
	} {
		if IsSystemLibrary(name) {
			t.Errorf("IsSystemLibrary(%q) = true, want false", name)
		}
	}
}

func TestFindSiblingRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	importer := filepath.Join(dir, "libmpv-2.dll")
	if err := os.WriteFile(importer, []byte("fake"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	for _, name := range []string{"../escape.dll", `..\escape.dll`, "", "sub/child.dll"} {
		if _, ok := FindSibling(importer, name); ok {
			t.Errorf("FindSibling(%q) found a file", name)
		}
	}
}

func TestFindSiblingIsCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	importer := filepath.Join(dir, "libmpv-2.dll")
	actual := filepath.Join(dir, "LibGCC_S_SEH-1.dll")
	if err := os.WriteFile(importer, []byte("fake"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.WriteFile(actual, []byte("fake"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	got, ok := FindSibling(importer, "libgcc_s_seh-1.dll")
	if !ok {
		t.Fatal("FindSibling did not find the case-folded library")
	}
	if !strings.EqualFold(filepath.Base(got), filepath.Base(actual)) {
		t.Fatalf("FindSibling = %q, want %q", got, actual)
	}
}

func TestSHA256(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte("abc"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	got, err := SHA256(path)
	if err != nil {
		t.Fatalf("SHA256: %v", err)
	}
	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got != want {
		t.Fatalf("SHA256 = %q, want %q", got, want)
	}
}

func TestIsPENonExecutable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte("not a PE"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if IsPE(path) {
		t.Fatal("IsPE reported a text file")
	}
}
