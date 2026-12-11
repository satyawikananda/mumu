package linpackage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseDesktopEntry(t *testing.T) {
	t.Parallel()

	data := `# A comment
[Desktop Entry]
Type=Application
Name=Mumu
Exec=/opt/mumu/mumu %U
Icon=mumu
StartupWMClass=mumu
Categories=AudioVideo;Video;Player;
NoDisplay=false

[Desktop Action New]
Name=New
Exec=mumu --new
`
	entry := parseDesktopEntry(data)
	if entry["Type"] != "Application" || entry["Exec"] != "/opt/mumu/mumu %U" {
		t.Fatalf("entry = %v", entry)
	}
	if entry["Icon"] != "mumu" || entry["StartupWMClass"] != "mumu" {
		t.Fatalf("icon keys = %v", entry)
	}
	if entry["Name"] == "New" {
		t.Fatal("parseDesktopEntry read a later group")
	}
}

func TestConfigTokensAndDeclares(t *testing.T) {
	t.Parallel()

	cfg := &config{}
	cfg.Linux.Depends.Deb = []string{"libasound2 | libasound2t64", "libnotify4 (>= 0.8)", "libsecret-1-0:any"}
	cfg.Linux.Depends.RPM = []string{"libasound.so.2()(64bit)", "libnotify >= 0.8"}
	cfg.Linux.Depends.Arch = []string{"alsa-lib", "libnotify"}

	tests := []struct {
		name    string
		format  string
		allowed []string
		want    bool
	}{
		{name: "deb first alternative", format: "deb", allowed: []string{"libasound2"}, want: true},
		{name: "deb second alternative", format: "deb", allowed: []string{"libasound2t64"}, want: true},
		{name: "deb version stripped", format: "deb", allowed: []string{"libnotify4"}, want: true},
		{name: "deb architecture stripped", format: "deb", allowed: []string{"libsecret-1-0"}, want: true},
		{name: "deb missing", format: "deb", allowed: []string{"libpulse0"}, want: false},
		{name: "rpm soname", format: "rpm", allowed: []string{"libasound.so.2()(64bit)"}, want: true},
		{name: "rpm version stays", format: "rpm", allowed: []string{"libnotify >= 0.8"}, want: true},
		{name: "rpm missing", format: "rpm", allowed: []string{"libpulse.so.0()(64bit)"}, want: false},
		{name: "arch", format: "arch", allowed: []string{"alsa-lib"}, want: true},
		{name: "arch missing", format: "arch", allowed: []string{"libpulse"}, want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := cfg.declares(test.format, test.allowed); got != test.want {
				t.Fatalf("declares(%q, %v) = %t, want %t", test.format, test.allowed, got, test.want)
			}
		})
	}
}

func TestValidateWebView(t *testing.T) {
	t.Parallel()

	disabled := false
	enabled := true

	tests := []struct {
		name    string
		webView *bool
		want    bool
	}{
		{name: "false", webView: &disabled, want: false},
		{name: "true", webView: &enabled, want: true},
		{name: "missing", webView: nil, want: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			cfg := &config{}
			cfg.Linux.WebView = test.webView
			err := cfg.validateWebView()
			if (err != nil) != test.want {
				t.Fatalf("validateWebView() error = %v, want error %t", err, test.want)
			}
		})
	}
}

func TestLoadConfigRejectsLegacyDepends(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "mygo.json")
	data := `{"linux":{"webview":false,"depends":["libnotify4"]}}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfig(path); err == nil {
		t.Fatal("loadConfig accepted the list form of linux.depends")
	}
}

func TestVerifyReportsMissingFiles(t *testing.T) {
	t.Parallel()

	stage := t.TempDir()
	if err := os.WriteFile(filepath.Join(stage, "mumu"), []byte("not an ELF"), 0o755); err != nil {
		t.Fatal(err)
	}

	report, err := Verify(Options{Stage: stage, Version: "0.1.0"})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !report.Failed() {
		t.Fatal("Verify accepted a stage with no runtime and a non-ELF executable")
	}
	if len(report.Checks) == 0 {
		t.Fatal("Verify recorded no checks")
	}

	names := map[string]bool{}
	for _, check := range report.Checks {
		names[check.Name] = true
	}
	for _, want := range []string{"executable", "sqlite-module", "runtime-manifest", "packages", "contents"} {
		if !names[want] {
			t.Fatalf("missing check %q in %v", want, names)
		}
	}
}

func TestCheckContentsRejectsWebSource(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "app.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	walked, err := walkStage(root)
	if err != nil {
		t.Fatal(err)
	}

	check := stage{root: root, executable: "mumu", files: walked}.checkContents()
	if check.Status != StatusError {
		t.Fatalf("checkContents = %+v, want an error", check)
	}
}

func TestCheckVersions(t *testing.T) {
	t.Parallel()

	runtime := RuntimeReport{Features: map[string]any{"glibc": "2.35", "glibcxx": "3.4.30"}}
	images := []Image{{Path: "libmpv/libavcodec.so.62", Versions: map[string]string{"GLIBC": "2.34", "GLIBCXX": "3.4.29"}}}

	checks := checkVersions(images, runtime)
	for _, check := range checks {
		if check.Status == StatusError {
			t.Fatalf("checkVersions(%v) = %+v, want no error", images, check)
		}
	}

	images[0].Versions["GLIBC"] = "2.39"
	checks = checkVersions(images, runtime)
	if checks[0].Status != StatusError {
		t.Fatalf("checkVersions accepted GLIBC 2.39 over a 2.35 baseline: %+v", checks[0])
	}
}

func TestWriteChecksums(t *testing.T) {
	t.Parallel()

	stage := t.TempDir()
	if err := os.WriteFile(filepath.Join(stage, "b.deb"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "a.deb"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}

	path, err := WriteChecksums(stage, "b.deb", "a.deb")
	if err != nil {
		t.Fatalf("WriteChecksums: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("checksums = %q, want two lines", data)
	}
	if !strings.HasSuffix(lines[0], "  a.deb") || !strings.HasSuffix(lines[1], "  b.deb") {
		t.Fatalf("checksums are not sorted: %q", data)
	}

	if _, err := WriteChecksums(stage, "a.deb", "a.deb"); err == nil {
		t.Fatal("WriteChecksums accepted a duplicate")
	}
	if _, err := WriteChecksums(stage, "../a.deb"); err == nil {
		t.Fatal("WriteChecksums accepted a path outside the stage")
	}
	if _, err := WriteChecksums(stage); err == nil {
		t.Fatal("WriteChecksums accepted an empty list")
	}
}

func TestReleaseFiles(t *testing.T) {
	t.Parallel()

	stage := t.TempDir()
	for _, name := range []string{
		"mumu_0.1.0_amd64.deb",
		"mumu-0.1.0-1.x86_64.rpm",
		"mumu-0.1.0-linux-amd64.tar.gz",
		"mumu-256x256.png",
		"mumu-512x512.png",
		"PKGBUILD",
		"LICENSE",
		"THIRD_PARTY_NOTICES.md",
		"install.sh",
	} {
		if err := os.WriteFile(filepath.Join(stage, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	files, err := ReleaseFiles(stage, "mumu")
	if err != nil {
		t.Fatalf("ReleaseFiles: %v", err)
	}
	want := []string{
		"PKGBUILD",
		"LICENSE",
		"THIRD_PARTY_NOTICES.md",
		"install.sh",
		"mumu-0.1.0-1.x86_64.rpm",
		"mumu-0.1.0-linux-amd64.tar.gz",
		"mumu-256x256.png",
		"mumu-512x512.png",
		"mumu_0.1.0_amd64.deb",
	}
	if strings.Join(files, "\n") == "" {
		t.Fatal("ReleaseFiles listed nothing")
	}
	for _, name := range want {
		if !contains(files, name) {
			t.Fatalf("ReleaseFiles = %v, missing %s", files, name)
		}
	}
}

func TestSystemLibrariesDeclared(t *testing.T) {
	t.Parallel()

	// The library the runtime is known to need must carry package names; an
	// empty entry would silently skip the declaration check.
	for _, soname := range []string{"libasound.so.2", "libpulse.so.0", "libssl.so.3", "libfontconfig.so.1"} {
		library, ok := systemLibraries[soname]
		if !ok {
			t.Fatalf("%s is not in the system table", soname)
		}
		if !library.declared() {
			t.Fatalf("%s has no package names", soname)
		}
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestCheckClosure(t *testing.T) {
	t.Parallel()

	bundled := map[string]bool{"libavcodec.so.62": true}
	images := []Image{{
		Path:   "libmpv/libmpv.so.2",
		Needed: []string{"libavcodec.so.62", "libc.so.6", "libmissing.so.1"},
	}}

	checks := stage{}.checkClosure(images, bundled)
	if checks[0].Status != StatusError {
		t.Fatalf("checkClosure = %+v, want an unresolved dependency error", checks[0])
	}
	if !strings.Contains(checks[0].Detail, "libmissing.so.1") {
		t.Fatalf("checkClosure detail = %q, want the missing soname", checks[0].Detail)
	}

	images[0].Needed = []string{"libavcodec.so.62", "libc.so.6", "libasound.so.2"}
	checks = stage{}.checkClosure(images, bundled)
	if checks[0].Status != StatusOK {
		t.Fatalf("checkClosure = %+v, want ok", checks[0])
	}
}

// The shipped mygo.json must declare every system library the verifier knows
// the bundle needs, for each package format. Drift between the table and the
// configuration would otherwise fail only on a built stage.
func TestMyGoConfigDeclaresSystemLibraries(t *testing.T) {
	cfg, err := loadConfig(filepath.Join("..", "..", "mygo.json"))
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if err := cfg.validateWebView(); err != nil {
		t.Fatalf("validateWebView: %v", err)
	}

	for soname, library := range systemLibraries {
		if !library.declared() {
			continue
		}
		for format, allowed := range map[string][]string{
			"deb":  library.Deb,
			"rpm":  library.RPM,
			"arch": library.Arch,
		} {
			if !cfg.declares(format, allowed) {
				t.Errorf("mygo.json linux.depends.%s does not declare %s (%v)",
					format, soname, allowed)
			}
		}
	}
}
