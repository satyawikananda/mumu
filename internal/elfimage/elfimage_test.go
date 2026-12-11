package elfimage

import (
	"debug/elf"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		a    string
		b    string
		want int
	}{
		{name: "equal", a: "2.35", b: "2.35", want: 0},
		{name: "missing component", a: "2.35", b: "2.35.0", want: 0},
		{name: "newer", a: "2.39", b: "2.35", want: 1},
		{name: "older", a: "2.9", b: "2.35", want: -1},
		{name: "symbol version", a: "3.4.30", b: "3.4.29", want: 1},
		{name: "empty", a: "", b: "2.0", want: -1},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := CompareVersions(test.a, test.b); got != test.want {
				t.Fatalf("CompareVersions(%q, %q) = %d, want %d", test.a, test.b, got, test.want)
			}
		})
	}
}

func TestSplitVersion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		value     string
		namespace string
		version   string
	}{
		{value: "GLIBC_2.34", namespace: "GLIBC", version: "2.34"},
		{value: "GLIBCXX_3.4.30", namespace: "GLIBCXX", version: "3.4.30"},
		{value: "CXXABI_1.3.13", namespace: "CXXABI", version: "1.3.13"},
		{value: "GLIBC_PRIVATE", namespace: "", version: ""},
		{value: "unversioned", namespace: "", version: ""},
		{value: "", namespace: "", version: ""},
	}

	for _, test := range tests {
		t.Run(test.value, func(t *testing.T) {
			t.Parallel()
			namespace, version := splitVersion(test.value)
			if namespace != test.namespace || version != test.version {
				t.Fatalf("splitVersion(%q) = %q, %q; want %q, %q",
					test.value, namespace, version, test.namespace, test.version)
			}
		})
	}
}

func TestMaxVersions(t *testing.T) {
	t.Parallel()

	// The namespace's newest requirement wins, and an unversioned symbol is
	// left out.
	got := maxVersions([]elf.ImportedSymbol{
		{Version: "GLIBC_2.2.5"},
		{Version: "GLIBC_2.34"},
		{Version: "GLIBC_2.17"},
		{Version: "GLIBCXX_3.4"},
		{Version: "GLIBCXX_3.4.30"},
		{Version: ""},
	})
	if got["GLIBC"] != "2.34" || got["GLIBCXX"] != "3.4.30" {
		t.Fatalf("maxVersions = %v, want GLIBC 2.34 and GLIBCXX 3.4.30", got)
	}
	if len(got) != 2 {
		t.Fatalf("maxVersions = %v, want two namespaces", got)
	}
}

func TestHasOrigin(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		runPath []string
		want    bool
	}{
		{name: "origin", runPath: []string{"$ORIGIN"}, want: true},
		{name: "origin among others", runPath: []string{"/usr/lib:$ORIGIN"}, want: true},
		{name: "absolute", runPath: []string{"/opt/mumu/libmpv"}, want: false},
		{name: "empty", runPath: nil, want: false},
		{name: "prefix only", runPath: []string{"$ORIGIN/../lib"}, want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			image := Image{RunPath: test.runPath}
			if got := image.HasOrigin(); got != test.want {
				t.Fatalf("HasOrigin() = %t, want %t", got, test.want)
			}
		})
	}
}

// Inspect rejects a file that is not ELF, with the path in the message.
func TestInspectRejectsNonELF(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "not-elf")
	if err := os.WriteFile(path, []byte("not an ELF image"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := Inspect(path)
	if err == nil {
		t.Fatal("Inspect accepted a non-ELF file")
	}
	if want := path; !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not name %q", err, want)
	}
}

// A Go test binary is a real ELF on Linux; Inspect reads its header and treats
// the missing dynamic symbol table as a static executable.
func TestInspectSelf(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the test binary is not ELF on " + runtime.GOOS)
	}

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	image, err := Inspect(executable)
	if err != nil {
		t.Fatalf("Inspect(%s): %v", executable, err)
	}
	if !image.IsExecutable() {
		t.Fatalf("self = class %v machine %v type %v, want an x86-64 executable",
			image.Class, image.Machine, image.Type)
	}
	if len(image.Versions) != 0 {
		t.Fatalf("static Go executable needs versions %v, want none", image.Versions)
	}
}
