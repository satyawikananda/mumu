package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

func TestConfigurePortablePathsWithoutMarker(t *testing.T) {
	ResetPortablePaths()
	t.Cleanup(ResetPortablePaths)

	enabled, err := ConfigurePortablePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ConfigurePortablePathsFrom: %v", err)
	}
	if enabled {
		t.Fatal("portable mode enabled without a marker")
	}
}

func TestConfigurePortablePathsWithMarker(t *testing.T) {
	ResetPortablePaths()
	t.Cleanup(ResetPortablePaths)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, PortableMarker), nil, 0o600); err != nil {
		t.Fatalf("WriteFile marker: %v", err)
	}

	enabled, err := ConfigurePortablePathsFrom(dir)
	if err != nil {
		t.Fatalf("ConfigurePortablePathsFrom: %v", err)
	}
	if !enabled {
		t.Fatal("portable mode not enabled with a marker")
	}

	want := filepath.Join(dir, "data")
	for name, got := range map[mygo.PathName]string{
		mygo.PathUserData: want,
		mygo.PathCache:    filepath.Join(want, "cache"),
		mygo.PathLogs:     filepath.Join(want, "logs"),
	} {
		path, err := mygo.App.Path(name)
		if err != nil {
			t.Fatalf("Path(%s): %v", name, err)
		}
		if path != got {
			t.Fatalf("Path(%s) = %q, want %q", name, path, got)
		}
	}
}
