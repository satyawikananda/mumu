package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

// PortableMarker is the file next to the executable that asks mumu to keep its
// library, cache and logs in <exe-dir>/data instead of the per-user directory.
//
// The portable archive ships it. An installed app does not, so an uninstaller
// removes only the installed program and leaves the per-user library untouched.
const PortableMarker = "portable"

// ConfigurePortablePaths applies the portable layout when the marker is next
// to the executable. It must run before mygo.App.Run and before any path is
// read.
func ConfigurePortablePaths() (bool, error) {
	exe, err := os.Executable()
	if err != nil {
		return false, fmt.Errorf("locate executable: %w", err)
	}

	return ConfigurePortablePathsFrom(filepath.Dir(exe))
}

// ConfigurePortablePathsFrom is ConfigurePortablePaths with an explicit
// directory, so the layout is testable without a packaged executable.
func ConfigurePortablePathsFrom(dir string) (bool, error) {
	marker := filepath.Join(dir, PortableMarker)
	if _, err := os.Stat(marker); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("inspect portable marker: %w", err)
	}

	data := filepath.Join(dir, "data")
	if err := os.MkdirAll(data, 0o700); err != nil {
		return false, fmt.Errorf("create portable data directory: %w", err)
	}

	mygo.App.SetPath(mygo.PathUserData, data)
	mygo.App.SetPath(mygo.PathCache, filepath.Join(data, "cache"))
	mygo.App.SetPath(mygo.PathLogs, filepath.Join(data, "logs"))

	return true, nil
}

// ResetPortablePaths clears the overrides ConfigurePortablePathsFrom set. Tests
// use it; production code only sets them once at startup.
func ResetPortablePaths() {
	mygo.App.SetPath(mygo.PathUserData, "")
	mygo.App.SetPath(mygo.PathCache, "")
	mygo.App.SetPath(mygo.PathLogs, "")
}
