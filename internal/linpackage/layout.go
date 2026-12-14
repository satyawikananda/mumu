package linpackage

import (
	"fmt"
	"image/png"
	"os"
	"path"
	"strings"
)

// checkLayout verifies desktop integration, notices and the release files, and
// returns the artifact names the report records.
func (s stage) checkLayout(version string) ([]Check, []string) {
	checks := []Check{
		s.checkDesktopEntry(),
		s.checkIcon(),
		s.checkInstallScript(),
		s.checkNotices(),
		s.checkContents(),
	}
	packageCheck, packages := s.checkPackages(version)
	return append(checks, packageCheck), packages
}

func (s stage) checkDesktopEntry() Check {
	name := s.executable + ".desktop"
	file, found := s.file(name)
	if !found {
		return errorf("desktop-entry", "missing %s", name)
	}
	data, err := os.ReadFile(file.abs)
	if err != nil {
		return failed("desktop-entry", err)
	}
	entry := parseDesktopEntry(string(data))

	problems := []string{}
	if entry["Type"] != "Application" {
		problems = append(problems, fmt.Sprintf("Type=%q", entry["Type"]))
	}
	if execValue := entry["Exec"]; execValue == "" {
		problems = append(problems, "Exec is empty")
	} else if fields := strings.Fields(execValue); len(fields) == 0 || path.Base(fields[0]) != s.executable {
		problems = append(problems, "Exec="+execValue)
	}
	if entry["Icon"] != s.executable {
		problems = append(problems, "Icon="+entry["Icon"])
	}
	if entry["StartupWMClass"] != s.executable {
		problems = append(problems, "StartupWMClass="+entry["StartupWMClass"])
	}
	if entry["Categories"] == "" {
		problems = append(problems, "Categories is empty")
	}
	if entry["Name"] == "" {
		problems = append(problems, "Name is empty")
	}
	if len(problems) > 0 {
		return errorf("desktop-entry", "%s: %s", name, strings.Join(problems, ", "))
	}
	return ok("desktop-entry", fmt.Sprintf("%s runs %s", name, entry["Exec"]))
}

// parseDesktopEntry returns the keys of the [Desktop Entry] group.
func parseDesktopEntry(data string) map[string]string {
	entry := map[string]string{}
	inEntry := false
	for line := range strings.SplitSeq(data, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
			continue
		case strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]"):
			inEntry = line == "[Desktop Entry]"
			continue
		}
		if !inEntry {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if ok {
			entry[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	return entry
}

func (s stage) checkIcon() Check {
	name := s.executable + ".png"
	file, found := s.file(name)
	if !found {
		return errorf("icon", "missing %s", name)
	}
	source, err := os.Open(file.abs)
	if err != nil {
		return failed("icon", err)
	}
	defer func() { _ = source.Close() }()

	config, err := png.DecodeConfig(source)
	if err != nil {
		return failed("icon", fmt.Errorf("decode %s: %w", name, err))
	}
	if config.Width != config.Height {
		return errorf("icon", "%s is %dx%d, want a square icon", name, config.Width, config.Height)
	}
	if config.Width < 64 {
		return errorf("icon", "%s is %d pixels wide, want at least 64", name, config.Width)
	}
	return ok("icon", fmt.Sprintf("%s, %dx%d", name, config.Width, config.Height))
}

func (s stage) checkInstallScript() Check {
	const name = "install.sh"
	file, found := s.file(name)
	if !found {
		return errorf("install-script", "missing %s", name)
	}
	if file.info.Mode()&0o111 == 0 {
		return errorf("install-script", "%s is not executable", name)
	}
	data, err := os.ReadFile(file.abs)
	if err != nil {
		return failed("install-script", err)
	}
	if !strings.HasPrefix(string(data), "#!/bin/sh") {
		return errorf("install-script", "%s does not start with #!/bin/sh", name)
	}
	return ok("install-script", name)
}

func (s stage) checkNotices() Check {
	missing := []string{}
	for _, name := range []string{"LICENSE", "THIRD_PARTY_NOTICES.md"} {
		if _, found := s.file(name); !found {
			missing = append(missing, name)
		}
	}
	licenses := false
	for _, file := range s.files {
		if strings.HasPrefix(file.rel, "licenses/") {
			licenses = true
			break
		}
	}
	if !licenses {
		missing = append(missing, "licenses/")
	}
	if len(missing) > 0 {
		return errorf("notices", "missing %s", strings.Join(missing, ", "))
	}
	return ok("notices", "LICENSE, THIRD_PARTY_NOTICES.md and licenses/")
}

// forbiddenSuffix lists build-only or web content that must never ship in the
// native app's stage.
var forbiddenSuffix = []string{".html", ".htm", ".js", ".css", ".map", ".a", ".debug"}

func (s stage) checkContents() Check {
	var offenders []string
	for _, file := range s.files {
		base := path.Base(file.rel)
		switch {
		case base == ".DS_Store", base == "Thumbs.db", base == "desktop.ini":
			offenders = append(offenders, file.rel)
			continue
		case strings.HasPrefix(file.rel, ".git/"), strings.Contains(file.rel, "/.git/"):
			offenders = append(offenders, file.rel)
			continue
		}
		for _, suffix := range forbiddenSuffix {
			if strings.HasSuffix(strings.ToLower(base), suffix) {
				offenders = append(offenders, file.rel)
				break
			}
		}
	}
	if len(offenders) > 0 {
		return errorf("contents", "build-only or web files ship: %s", strings.Join(offenders, ", "))
	}
	return ok("contents", fmt.Sprintf("%d files, no web or build-only content", len(s.files)))
}

func (s stage) checkPackages(version string) (Check, []string) {
	names := s.packages(version)

	var missing []string
	deb := s.firstWith(names, func(name string) bool {
		return strings.HasPrefix(name, s.executable+"_") && strings.HasSuffix(name, "_amd64.deb")
	})
	if deb == "" {
		missing = append(missing, "Debian package")
	}
	rpm := s.firstWith(names, func(name string) bool {
		return strings.HasPrefix(name, s.executable+"-") && strings.HasSuffix(name, ".x86_64.rpm")
	})
	if rpm == "" {
		missing = append(missing, "RPM package")
	}
	if s.firstWith(names, func(name string) bool { return name == "PKGBUILD" }) == "" {
		missing = append(missing, "PKGBUILD")
	}
	archive := s.executable + "-" + version + "-linux-amd64.tar.gz"
	if version != "" && s.firstWith(names, func(name string) bool { return name == archive }) == "" {
		missing = append(missing, archive)
	}
	for _, size := range []string{"256x256", "512x512"} {
		icon := fmt.Sprintf("%s-%s.png", s.executable, size)
		if s.firstWith(names, func(name string) bool { return name == icon }) == "" {
			missing = append(missing, icon)
		}
	}
	if len(missing) > 0 {
		return errorf("packages", "missing %s", strings.Join(missing, ", ")), names
	}

	releases := []string{deb, rpm, archive, "PKGBUILD"}
	return ok("packages", strings.Join(releases, ", ")), names
}

// packages lists the release files the stage holds.
func (s stage) packages(version string) []string {
	wanted := map[string]bool{"PKGBUILD": true}
	for _, size := range []string{"256x256", "512x512"} {
		wanted[fmt.Sprintf("%s-%s.png", s.executable, size)] = true
	}
	if version != "" {
		wanted[s.executable+"-"+version+"-linux-amd64.tar.gz"] = true
	}

	var names []string
	for _, file := range s.files {
		if strings.Contains(file.rel, "/") {
			continue
		}
		switch {
		case wanted[file.rel]:
		case strings.HasPrefix(file.rel, s.executable+"_") && strings.HasSuffix(file.rel, "_amd64.deb"):
		case strings.HasPrefix(file.rel, s.executable+"-") && strings.HasSuffix(file.rel, ".x86_64.rpm"):
		default:
			continue
		}
		names = append(names, file.rel)
	}
	return names
}

func (s stage) firstWith(names []string, match func(string) bool) string {
	for _, name := range names {
		if match(name) {
			return name
		}
	}
	return ""
}

// ReleaseFiles lists the artifacts a release publishes beside the stage files.
func ReleaseFiles(stage, executable string) ([]string, error) {
	s, err := newStage(stage, executable)
	if err != nil {
		return nil, err
	}

	version := ""
	suffix := "-linux-amd64.tar.gz"
	for _, file := range s.files {
		if strings.Contains(file.rel, "/") {
			continue
		}
		if strings.HasPrefix(file.rel, executable+"-") && strings.HasSuffix(file.rel, suffix) {
			version = strings.TrimSuffix(strings.TrimPrefix(file.rel, executable+"-"), suffix)
		}
	}

	names := s.packages(version)
	for _, extra := range []string{"LICENSE", "THIRD_PARTY_NOTICES.md", "install.sh"} {
		if s.has(extra) {
			names = append(names, extra)
		}
	}
	return names, nil
}

func newStage(root, executable string) (stage, error) {
	cleanRoot, err := cleanStage(root)
	if err != nil {
		return stage{}, err
	}
	name, err := cleanName(executable)
	if err != nil {
		return stage{}, err
	}
	files, err := walkStage(cleanRoot)
	if err != nil {
		return stage{}, err
	}
	return stage{root: cleanRoot, executable: name, files: files}, nil
}
