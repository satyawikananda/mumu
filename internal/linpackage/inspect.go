package linpackage

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"mumu/internal/elfimage"
	"mumu/internal/mpvmanifest"
)

// checkExecutable proves the stage entry point is a runnable x86-64 ELF.
func (s stage) checkExecutable() (Check, []Image) {
	path, err := s.join(s.executable)
	if err != nil {
		return failed("executable", err), nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return failed("executable", err), nil
	}
	if !info.Mode().IsRegular() {
		return errorf("executable", "%s is not a regular file", s.executable), nil
	}
	if info.Mode()&0o111 == 0 {
		return errorf("executable", "%s is not executable", s.executable), nil
	}

	image, err := elfimage.Inspect(path)
	if err != nil {
		return failed("executable", err), nil
	}
	if !image.IsExecutable() {
		return errorf("executable", "%s is class %v machine %v type %v, want an x86-64 executable",
			s.executable, image.Class, image.Machine, image.Type), nil
	}

	record, err := imageRecord(s.executable, path, image)
	if err != nil {
		return failed("executable", err), nil
	}
	return ok("executable", fmt.Sprintf("%s, %d bytes", s.executable, info.Size())), []Image{record}
}

// checkSQLite proves the bundled SQLite native module is present and x86-64.
func (s stage) checkSQLite() (Check, []Image) {
	const name = "libSqlitecore.so"
	file, found := s.file(name)
	if !found {
		return errorf("sqlite-module", "missing %s", name), nil
	}
	image, err := elfimage.Inspect(file.abs)
	if err != nil {
		return failed("sqlite-module", err), nil
	}
	if !image.IsSharedObject() {
		return errorf("sqlite-module", "%s is class %v machine %v type %v, want an x86-64 shared object",
			name, image.Class, image.Machine, image.Type), nil
	}
	record, err := imageRecord(name, file.abs, image)
	if err != nil {
		return failed("sqlite-module", err), nil
	}
	return ok("sqlite-module", fmt.Sprintf("%s, %d bytes", name, file.info.Size())), []Image{record}
}

// checkRuntime verifies the pinned libmpv manifest and every bundled library.
func (s stage) checkRuntime() (RuntimeReport, []Check, []Image, map[string]bool) {
	manifest, manifestCheck := s.readRuntimeManifest()
	report := RuntimeReport{
		Target:   manifest.Target,
		Features: manifest.FeatureMap(),
	}
	if manifestCheck.Status == StatusError {
		return report, []Check{manifestCheck}, nil, map[string]bool{}
	}

	dir, err := s.join(RuntimeDir)
	if err != nil {
		return report, []Check{manifestCheck, failed("runtime-files", err)}, nil, map[string]bool{}
	}

	var checks []Check
	var images []Image
	bundled := map[string]bool{}
	listed := map[string]bool{}

	for _, file := range manifest.Files {
		listed[file.Name] = true
		path := filepath.Join(dir, file.Name)
		sum, err := mpvmanifest.VerifyFile(dir, file)
		if err != nil {
			checks = append(checks, failed("runtime-files", err))
			continue
		}
		report.Files++
		report.Bytes += file.Bytes

		if !isLibraryName(file.Name) {
			continue
		}
		image, err := elfimage.Inspect(path)
		if err != nil {
			checks = append(checks, failed("runtime-files", err))
			continue
		}
		switch {
		case !image.IsSharedObject():
			checks = append(checks, errorf("runtime-files", "%s is class %v machine %v type %v, want an x86-64 shared object",
				file.Name, image.Class, image.Machine, image.Type))
			continue
		case image.SONAME != file.Name:
			checks = append(checks, errorf("runtime-files", "%s has SONAME %q; the flat stage names a library after its SONAME",
				file.Name, image.SONAME))
			continue
		case !image.HasOrigin():
			checks = append(checks, errorf("runtime-runpath", "%s searches %v, want $ORIGIN", file.Name, image.RunPath))
			continue
		}
		bundled[file.Name] = true
		record, err := imageRecordWithHash(RuntimeDir+"/"+file.Name, path, image, sum)
		if err != nil {
			checks = append(checks, failed("runtime-files", err))
			continue
		}
		images = append(images, record)
	}

	if !listed[RuntimeLibrary] {
		checks = append(checks, errorf("runtime-manifest", "manifest does not pin %s, the library the loader opens", RuntimeLibrary))
	}
	for _, file := range s.files {
		if !strings.HasPrefix(file.rel, RuntimeDir+"/") {
			continue
		}
		name := filepath.Base(file.rel)
		if name == RuntimeManifest {
			continue
		}
		if !listed[name] {
			checks = append(checks, errorf("runtime-files", "%s is not in the manifest", file.rel))
		}
	}

	switch {
	case len(images) == 0:
		checks = append(checks, errorf("runtime-files", "the stage ships no inspectable libraries"))
	case hasRuntimeErrors(checks):
	default:
		checks = append(checks, ok("runtime-files",
			fmt.Sprintf("%d files, %d libraries, %d bytes", report.Files, len(images), report.Bytes)))
	}

	return report, append([]Check{manifestCheck}, checks...), images, bundled
}

func hasRuntimeErrors(checks []Check) bool {
	for _, check := range checks {
		if check.Status == StatusError {
			return true
		}
	}
	return false
}

// checkClosure proves every shipped ELF resolves its dependencies beside
// itself or through a declared system library.
func (s stage) checkClosure(images []Image, bundled map[string]bool) []Check {
	var missing []string
	used := map[string]bool{}

	for _, image := range images {
		for _, needed := range image.Needed {
			switch {
			case bundled[needed]:
			case isSystemLibrary(needed):
				used[needed] = true
			default:
				missing = append(missing, image.Path+" needs "+needed)
			}
		}
	}
	if len(missing) > 0 {
		return []Check{errorf("closure",
			"unresolved dependencies: %s; bundle each library, or add its soname to internal/linpackage/systemLibraries and mygo.json linux.depends",
			strings.Join(missing, "; "))}
	}

	return []Check{ok("closure", fmt.Sprintf("%d libraries, %d system libraries", len(bundled), len(used)))}
}

// checkVersions compares every image's newest required symbol version with the
// baseline the runtime build and its dependencies declare.
func checkVersions(images []Image, runtime RuntimeReport) []Check {
	baseline, _ := runtime.Features["glibc"].(string)
	if baseline == "" {
		return []Check{errorf("glibc", "the runtime manifest declares no glibc baseline")}
	}

	var checks []Check
	newest, worst := "", ""
	for _, image := range images {
		requirement := image.Versions["GLIBC"]
		if requirement == "" {
			continue
		}
		if newest == "" || elfimage.CompareVersions(requirement, newest) > 0 {
			newest = requirement
		}
		if elfimage.CompareVersions(requirement, baseline) > 0 && worst == "" {
			worst = image.Path + " needs GLIBC_" + requirement
		}
	}
	switch {
	case worst != "":
		checks = append(checks, errorf("glibc", "%s, baseline is %s", worst, baseline))
	case newest == "":
		checks = append(checks, ok("glibc", "no imported GLIBC symbols; baseline "+baseline))
	default:
		checks = append(checks, ok("glibc", fmt.Sprintf("max GLIBC %s, baseline %s", newest, baseline)))
	}

	for _, namespace := range []string{"GLIBCXX", "CXXABI"} {
		declared, _ := runtime.Features[strings.ToLower(namespace)].(string)
		highest := ""
		for _, image := range images {
			requirement := image.Versions[namespace]
			if requirement != "" && (highest == "" || elfimage.CompareVersions(requirement, highest) > 0) {
				highest = requirement
			}
		}
		switch {
		case highest == "":
		case declared == "":
			checks = append(checks, warn(namespace, "max "+highest+"; the runtime manifest declares no baseline"))
		case elfimage.CompareVersions(highest, declared) > 0:
			checks = append(checks, errorf(namespace, "max %s exceeds the declared %s", highest, declared))
		default:
			checks = append(checks, ok(namespace, "max "+highest+", declared "+declared))
		}
	}
	return checks
}

// checkDependencies proves each system library the bundle needs is declared in
// mygo.json for every package format.
func (s stage) checkDependencies(images []Image, bundled map[string]bool) []Check {
	used := map[string]bool{}
	for _, image := range images {
		for _, needed := range image.Needed {
			if !bundled[needed] && isSystemLibrary(needed) {
				used[needed] = true
			}
		}
	}

	if s.config == nil {
		return []Check{warn("dependencies", fmt.Sprintf("%d system libraries; -config not set, declarations not checked", len(used)))}
	}

	var checks []Check
	if err := s.config.validateWebView(); err != nil {
		checks = append(checks, failed("webview", err))
	} else {
		checks = append(checks, ok("webview", "linux.webview is false"))
	}

	var missing []string
	for needed := range used {
		library, ok := systemLibraries[needed]
		if !ok || !library.declared() {
			continue
		}
		if !s.config.declares("deb", library.Deb) {
			missing = append(missing, needed+" (deb)")
		}
		if !s.config.declares("rpm", library.RPM) {
			missing = append(missing, needed+" (rpm)")
		}
		if !s.config.declares("arch", library.Arch) {
			missing = append(missing, needed+" (arch)")
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return append(checks, errorf("dependencies", "mygo.json linux.depends omits %s", strings.Join(missing, ", ")))
	}

	return append(checks, ok("dependencies", fmt.Sprintf("%d system libraries declared for deb, rpm and arch", len(used))))
}

func imageRecord(rel, path string, image elfimage.Image) (Image, error) {
	sum, err := mpvmanifest.SHA256(path)
	if err != nil {
		return Image{}, err
	}
	return imageRecordWithHash(rel, path, image, sum)
}

// imageRecordWithHash records an image whose SHA-256 the caller already
// computed, so the runtime closure is hashed once per file.
func imageRecordWithHash(rel, path string, image elfimage.Image, sum string) (Image, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Image{}, fmt.Errorf("stat %s: %w", path, err)
	}
	return Image{
		Path:     rel,
		Bytes:    info.Size(),
		SHA256:   sum,
		Class:    image.Class.String(),
		Machine:  image.Machine.String(),
		Type:     image.Type.String(),
		SONAME:   image.SONAME,
		Needed:   image.Needed,
		RunPath:  image.RunPath,
		Versions: image.Versions,
	}, nil
}

// isLibraryName reports whether a runtime file is a shared library.
func isLibraryName(name string) bool {
	return strings.Contains(name, ".so")
}
