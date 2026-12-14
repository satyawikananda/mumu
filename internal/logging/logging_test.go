package logging

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenCreatesLogAndWrites(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested")
	setup, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = setup.Close() })

	if setup.Path() != filepath.Join(dir, FileName) {
		t.Fatalf("Path = %q", setup.Path())
	}

	logger := slog.New(setup.Handler(false))
	logger.Info("startup", "version", "0.1.0")

	data, err := os.ReadFile(setup.Path())
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(data), "startup") || !strings.Contains(string(data), "0.1.0") {
		t.Fatalf("log = %q", data)
	}
}

func TestOpenRotatesOversizedLog(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	oversized := strings.Repeat("x", int(MaxBytes)+1)
	if err := os.WriteFile(path, []byte(oversized), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	setup, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = setup.Close() })

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat new log: %v", err)
	}
	if info.Size() != 0 {
		t.Fatalf("new log size = %d, want 0", info.Size())
	}
	backup, err := os.Stat(path + ".1")
	if err != nil {
		t.Fatalf("Stat backup: %v", err)
	}
	if backup.Size() != int64(len(oversized)) {
		t.Fatalf("backup size = %d, want %d", backup.Size(), len(oversized))
	}
}

func TestHandlerWithoutFileDoesNotPanic(t *testing.T) {
	setup, err := Open("")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	logger := slog.New(setup.Handler(true))
	logger.Debug("debug without a file")
	if setup.Path() != "" {
		t.Fatalf("Path = %q, want empty", setup.Path())
	}
	if err := setup.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
