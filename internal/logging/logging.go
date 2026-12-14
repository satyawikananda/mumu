// Package logging owns mumu's bounded on-disk log.
//
// The logger exists because a packaged Windows app starts without a console:
// a failed launch otherwise leaves no evidence. It writes one size-capped file
// beside the app's user data, rotates the previous file once, and never echoes
// environment variables or credentials.
package logging

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

const (
	// FileName is the log file inside the log directory.
	FileName = "mumu.log"
	// MaxBytes bounds one log file before it rotates to FileName+".1".
	MaxBytes int64 = 4 << 20
)

// Setup owns the open log file and its path.
type Setup struct {
	path string
	file *os.File
}

// Open creates dir when needed, rotates an oversized log, and opens the log
// for appending. An empty dir returns a setup without a file, for callers that
// can only log to stderr.
func Open(dir string) (*Setup, error) {
	if dir == "" {
		return &Setup{}, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create log directory: %w", err)
	}

	path := filepath.Join(dir, FileName)
	if err := rotate(path); err != nil {
		return nil, err
	}

	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open log: %w", err)
	}

	return &Setup{path: path, file: file}, nil
}

// Path returns the log file path, or "" without a file.
func (s *Setup) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// Handler returns a slog handler that writes to the log file, and to stderr
// when the process has a terminal. It never fails a request because a write
// failed: the caller would have nowhere left to report it.
func (s *Setup) Handler(debug bool) slog.Handler {
	level := slog.LevelInfo
	if debug {
		level = slog.LevelDebug
	}

	var writers []io.Writer
	if s != nil && s.file != nil {
		writers = append(writers, s.file)
	}
	if stderrIsTerminal() {
		writers = append(writers, os.Stderr)
	}

	writer := io.Discard
	switch len(writers) {
	case 1:
		writer = writers[0]
	case 2:
		writer = io.MultiWriter(writers...)
	}

	return slog.NewTextHandler(writer, &slog.HandlerOptions{Level: level})
}

// Close releases the log file. It is safe to call more than once.
func (s *Setup) Close() error {
	if s == nil || s.file == nil {
		return nil
	}
	err := s.file.Close()
	s.file = nil
	if err != nil && !errors.Is(err, os.ErrClosed) {
		return err
	}
	return nil
}

func rotate(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect log: %w", err)
	}
	if info.Size() < MaxBytes {
		return nil
	}

	backup := path + ".1"
	if err := os.Remove(backup); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove old log backup: %w", err)
	}
	if err := os.Rename(path, backup); err != nil {
		return fmt.Errorf("rotate log: %w", err)
	}

	return nil
}

func stderrIsTerminal() bool {
	info, err := os.Stderr.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
