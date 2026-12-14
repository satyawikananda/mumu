// Package winpe inspects Windows PE images without a Windows host.
//
// The packaging gate needs the architecture and import closure of the app, the
// libmpv closure and the SQLite module. debug/pe reads those on every platform,
// so the same checks run on macOS, Linux and Windows CI.
package winpe

import (
	"crypto/sha256"
	"debug/pe"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// MachineAMD64 is IMAGE_FILE_MACHINE_AMD64.
	MachineAMD64 uint16 = 0x8664
	// MachineI386 is IMAGE_FILE_MACHINE_I386, the NSIS installer stub.
	MachineI386 uint16 = 0x014c
	// SubsystemGUI is IMAGE_SUBSYSTEM_WINDOWS_GUI.
	SubsystemGUI uint16 = 2
	// SubsystemConsole is IMAGE_SUBSYSTEM_WINDOWS_CUI.
	SubsystemConsole uint16 = 3
)

// Image describes the PE headers and imports the packaging gate checks.
type Image struct {
	Path            string
	Machine         uint16
	Is64            bool
	Subsystem       uint16
	Imports         []string
	HasDelayImports bool
}

// MissingImport reports one non-system library that no sibling file provides.
type MissingImport struct {
	Importer string
	Library  string
}

// Inspect reads the PE headers and regular import table of path.
func Inspect(path string) (Image, error) {
	file, err := pe.Open(path)
	if err != nil {
		return Image{}, fmt.Errorf("open PE %s: %w", filepath.Base(path), err)
	}
	defer func() { _ = file.Close() }()

	image := Image{
		Path:    path,
		Machine: file.Machine,
		Is64:    file.Machine == MachineAMD64,
	}

	switch header := file.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		image.Subsystem = header.Subsystem
		image.HasDelayImports = header.DataDirectory[13].VirtualAddress != 0
	case *pe.OptionalHeader32:
		image.Subsystem = header.Subsystem
		image.HasDelayImports = header.DataDirectory[13].VirtualAddress != 0
	default:
		return Image{}, fmt.Errorf("PE %s has no optional header", filepath.Base(path))
	}

	imports, err := file.ImportedLibraries()
	if err != nil {
		return Image{}, fmt.Errorf("read imports of %s: %w", filepath.Base(path), err)
	}
	image.Imports = imports

	return image, nil
}

// IsSystemLibrary reports whether name is provided by Windows, so it must not
// ship with the app. API sets and known system DLLs are accepted; anything else
// has to be in the stage.
func IsSystemLibrary(name string) bool {
	lower := strings.ToLower(filepath.Base(strings.ReplaceAll(name, `\`, "/")))
	if strings.HasPrefix(lower, "api-ms-win-") || strings.HasPrefix(lower, "ext-ms-win-") {
		return true
	}
	return slices.Contains(systemLibraries, lower)
}

// FindSibling resolves an import next to its importer. Windows resolves DLL
// imports from the importing DLL's directory; a case-insensitive lookup mirrors
// Windows on a case-sensitive staging filesystem.
func FindSibling(importer, library string) (string, bool) {
	if library == "" || filepath.Base(library) != library ||
		strings.ContainsAny(library, `/\`) {
		return "", false
	}

	dir := filepath.Dir(importer)
	candidate := filepath.Join(dir, library)
	if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
		return candidate, true
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(entry.Name(), library) {
			continue
		}
		return filepath.Join(dir, entry.Name()), true
	}

	return "", false
}

// Closure walks the non-system imports of entries and returns every file that
// must ship. It refuses an image with delay-load imports rather than pretending
// the closure is complete.
func Closure(entries ...string) ([]string, []MissingImport, error) {
	queue := slices.Clone(entries)
	seen := map[string]bool{}
	var found []string
	var missing []MissingImport

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]

		clean := filepath.Clean(current)
		if seen[clean] {
			continue
		}
		seen[clean] = true

		image, err := Inspect(clean)
		if err != nil {
			return nil, nil, err
		}
		if image.HasDelayImports {
			return nil, nil, fmt.Errorf("%s uses delay-load imports, which are not inspected", filepath.Base(clean))
		}
		if !image.Is64 {
			return nil, nil, fmt.Errorf("%s is not an amd64 PE image", filepath.Base(clean))
		}
		found = append(found, clean)

		for _, library := range image.Imports {
			if IsSystemLibrary(library) {
				continue
			}
			sibling, ok := FindSibling(clean, library)
			if !ok {
				missing = append(missing, MissingImport{Importer: filepath.Base(clean), Library: library})
				continue
			}
			queue = append(queue, sibling)
		}
	}

	slices.Sort(found)

	return found, missing, nil
}

// SHA256 returns the lowercase hex digest of path.
func SHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", filepath.Base(path), err)
	}
	defer func() { _ = file.Close() }()

	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", fmt.Errorf("hash %s: %w", filepath.Base(path), err)
	}

	return hex.EncodeToString(hash.Sum(nil)), nil
}

// IsPE reports whether path starts with the DOS and PE signatures.
func IsPE(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()

	var dos [64]byte
	if _, err := io.ReadFull(file, dos[:]); err != nil {
		return false
	}
	if string(dos[:2]) != "MZ" {
		return false
	}

	var signature [4]byte
	offset := int64(dos[0x3c]) | int64(dos[0x3d])<<8 | int64(dos[0x3e])<<16 | int64(dos[0x3f])<<24
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return false
	}
	if _, err := io.ReadFull(file, signature[:]); err != nil {
		return false
	}

	return string(signature[:]) == "PE\x00\x00"
}

var systemLibraries = []string{
	"advapi32.dll",
	"avrt.dll",
	"bcrypt.dll",
	"cabinet.dll",
	"cfgmgr32.dll",
	"comctl32.dll",
	"comdlg32.dll",
	"crypt32.dll",
	"d2d1.dll",
	"d3d11.dll",
	"dbghelp.dll",
	"dnsapi.dll",
	"dsound.dll",
	"dwmapi.dll",
	"dwrite.dll",
	"dxgi.dll",
	"gdi32.dll",
	"hid.dll",
	"imagehlp.dll",
	"imm32.dll",
	"iphlpapi.dll",
	"kernel32.dll",
	"kernelbase.dll",
	"mf.dll",
	"mfplat.dll",
	"mfreadwrite.dll",
	"mpr.dll",
	"msimg32.dll",
	"mswsock.dll",
	"msvcrt.dll",
	"netapi32.dll",
	"ncrypt.dll",
	"normaliz.dll",
	"ntasn1.dll",
	"ntdll.dll",
	"ole32.dll",
	"oleaut32.dll",
	"opengl32.dll",
	"powrprof.dll",
	"propsys.dll",
	"psapi.dll",
	"rpcrt4.dll",
	"sechost.dll",
	"secur32.dll",
	"setupapi.dll",
	"shcore.dll",
	"shell32.dll",
	"shlwapi.dll",
	"sspicli.dll",
	"urlmon.dll",
	"user32.dll",
	"userenv.dll",
	"usp10.dll",
	"ucrtbase.dll",
	"uxtheme.dll",
	"version.dll",
	"winhttp.dll",
	"wininet.dll",
	"winmm.dll",
	"winspool.drv",
	"wintrust.dll",
	"wldap32.dll",
	"ws2_32.dll",
	"wtsapi32.dll",
}
