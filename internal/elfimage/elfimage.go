// Package elfimage inspects the ELF binaries a packaged Linux build ships.
//
// The verifier uses it to prove that every bundled library is an x86-64 image
// that resolves its dependencies beside itself, and that no shipped file needs
// a newer glibc than the documented baseline. It parses with the standard
// library's debug/elf: no readelf, objdump or Go toolchain is required on the
// machine that verifies a stage.
package elfimage

import (
	"debug/elf"
	"fmt"
	"strconv"
	"strings"
)

// Image is the subset of an ELF file a packaged app depends on.
type Image struct {
	Path     string
	Class    elf.Class
	Machine  elf.Machine
	Type     elf.Type
	SONAME   string
	Needed   []string
	RunPath  []string
	Versions map[string]string
	Symbols  int
}

// Inspect reads path and returns its identity and dynamic requirements.
//
// A static executable has no dynamic symbol table; Inspect then reports no
// versions and no dependencies, which is the expected shape of the Go app.
func Inspect(path string) (Image, error) {
	file, err := elf.Open(path)
	if err != nil {
		return Image{}, fmt.Errorf("open ELF %s: %w", path, err)
	}
	defer func() { _ = file.Close() }()

	return inspect(path, file)
}

func inspect(path string, file *elf.File) (Image, error) {
	image := Image{
		Path:    path,
		Class:   file.Class,
		Machine: file.Machine,
		Type:    file.Type,
	}

	soname, err := dynamicStrings(path, file, elf.DT_SONAME)
	if err != nil {
		return Image{}, err
	}
	if len(soname) > 0 {
		image.SONAME = soname[0]
	}

	if image.Needed, err = dynamicStrings(path, file, elf.DT_NEEDED); err != nil {
		return Image{}, err
	}
	runPath, err := dynamicStrings(path, file, elf.DT_RUNPATH)
	if err != nil {
		return Image{}, err
	}
	rpath, err := dynamicStrings(path, file, elf.DT_RPATH)
	if err != nil {
		return Image{}, err
	}
	image.RunPath = runPath
	image.RunPath = append(image.RunPath, rpath...)

	// A static executable has no .dynsym and therefore no imported versions.
	// A dynamic image whose symbol table cannot be read is an error: skipping
	// it would hide a glibc requirement from the release check.
	if file.Section(".dynsym") != nil {
		symbols, err := file.ImportedSymbols()
		if err != nil {
			return Image{}, fmt.Errorf("read imported symbols from %s: %w", path, err)
		}
		image.Symbols = len(symbols)
		image.Versions = maxVersions(symbols)
	}

	return image, nil
}

func dynamicStrings(path string, file *elf.File, tag elf.DynTag) ([]string, error) {
	values, err := file.DynString(tag)
	if err != nil {
		return nil, fmt.Errorf("read %s from %s: %w", tag, path, err)
	}
	return values, nil
}

// maxVersions records the newest required version of each versioned symbol
// namespace, as GLIBC_2.34 and GLIBCXX_3.4.30 name them.
func maxVersions(symbols []elf.ImportedSymbol) map[string]string {
	versions := map[string]string{}
	for _, symbol := range symbols {
		namespace, version := splitVersion(symbol.Version)
		if namespace == "" {
			continue
		}
		if current, ok := versions[namespace]; !ok || CompareVersions(version, current) > 0 {
			versions[namespace] = version
		}
	}
	if len(versions) == 0 {
		return nil
	}
	return versions
}

// splitVersion splits GLIBC_2.34 into its namespace and numeric version. A
// private or unversioned symbol yields an empty namespace.
func splitVersion(value string) (string, string) {
	namespace, version, ok := strings.Cut(value, "_")
	if !ok || namespace == "" || version == "" {
		return "", ""
	}
	if _, err := strconv.Atoi(strings.SplitN(version, ".", 2)[0]); err != nil {
		return "", ""
	}
	return namespace, version
}

// CompareVersions compares dotted numeric versions, as 2.9 and 2.35, and
// returns -1, 0 or 1. Missing components count as zero, so 2.34 equals 2.34.0.
func CompareVersions(a, b string) int {
	left, right := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(left) || i < len(right); i++ {
		difference := component(left, i) - component(right, i)
		switch {
		case difference < 0:
			return -1
		case difference > 0:
			return 1
		}
	}
	return 0
}

func component(parts []string, index int) int {
	if index >= len(parts) {
		return 0
	}
	value, err := strconv.Atoi(parts[index])
	if err != nil {
		return 0
	}
	return value
}

// HasOrigin reports whether the image searches its own directory, what the
// runtime needs to find the libraries bundled beside libmpv.so.2.
func (i Image) HasOrigin() bool {
	for _, entry := range i.RunPath {
		for _, directory := range strings.Split(entry, ":") {
			if directory == "$ORIGIN" {
				return true
			}
		}
	}
	return false
}

// IsExecutable reports whether the image is a 64-bit x86-64 executable or
// position-independent executable.
func (i Image) IsExecutable() bool {
	return i.Class == elf.ELFCLASS64 && i.Machine == elf.EM_X86_64 &&
		(i.Type == elf.ET_EXEC || i.Type == elf.ET_DYN)
}

// IsSharedObject reports whether the image is a 64-bit x86-64 shared library.
func (i Image) IsSharedObject() bool {
	return i.Class == elf.ELFCLASS64 && i.Machine == elf.EM_X86_64 && i.Type == elf.ET_DYN
}
