// Package mpvmanifest reads and verifies the runtime.json a packaged app ships
// beside libmpv.
//
// The manifest pins the exact files and SHA-256 hashes of the runtime. The
// release verifier and the app's --diagnostics both read it, so a truncated or
// tampered library is reported as an error instead of a vague loader failure.
package mpvmanifest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Name is the manifest file the runtime build writes and the app reads.
const Name = "runtime.json"

// Manifest is the pinned description of one platform's libmpv runtime.
type Manifest struct {
	Schema   int      `json:"schema"`
	Target   string   `json:"target"`
	Features Features `json:"features"`
	Files    []File   `json:"files"`
}

// Features records what the runtime was built with and its ABI baseline.
type Features struct {
	TLS       string `json:"tls"`
	Subtitles string `json:"subtitles"`
	Audio     string `json:"audio"`
	Video     string `json:"video"`
	GPL       bool   `json:"gpl"`
	GLIBC     string `json:"glibc"`
	GLIBCXX   string `json:"glibcxx"`
	CXXABI    string `json:"cxxabi"`
}

// File is one pinned runtime file.
type File struct {
	Name   string `json:"name"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// Read parses dir/runtime.json. It does not yet verify the files it names.
func Read(dir string) (Manifest, error) {
	path := filepath.Join(dir, Name)
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("read runtime manifest %s: %w", path, err)
	}

	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("parse runtime manifest %s: %w", path, err)
	}
	return manifest, nil
}

// FeatureMap returns the features for the JSON report, with zero values left
// out so an older manifest stays readable.
func (m Manifest) FeatureMap() map[string]any {
	features := map[string]any{
		"video": m.Features.Video,
		"gpl":   m.Features.GPL,
	}
	for key, value := range map[string]string{
		"tls":       m.Features.TLS,
		"subtitles": m.Features.Subtitles,
		"audio":     m.Features.Audio,
		"glibc":     m.Features.GLIBC,
		"glibcxx":   m.Features.GLIBCXX,
		"cxxabi":    m.Features.CXXABI,
	} {
		if value != "" {
			features[key] = value
		}
	}
	return features
}

// Verify proves every named file is a regular file of the pinned size and
// SHA-256. Names must stay inside dir and appear once.
func (m Manifest) Verify(dir string) error {
	if len(m.Files) == 0 {
		return errors.New("runtime manifest pins no files")
	}

	seen := map[string]bool{}
	for _, file := range m.Files {
		if err := checkName(file.Name); err != nil {
			return err
		}
		if seen[file.Name] {
			return fmt.Errorf("runtime manifest lists %s twice", file.Name)
		}
		seen[file.Name] = true
		if _, err := VerifyFile(dir, file); err != nil {
			return err
		}
	}
	return nil
}

// VerifyFile checks one pinned file and returns the SHA-256 it actually has.
func VerifyFile(dir string, file File) (string, error) {
	if err := checkName(file.Name); err != nil {
		return "", err
	}
	path := filepath.Join(dir, file.Name)
	info, err := os.Lstat(path)
	switch {
	case err != nil:
		return "", fmt.Errorf("runtime file %s: %w", file.Name, err)
	case info.Mode()&os.ModeSymlink != 0:
		return "", fmt.Errorf("runtime file %s is a symbolic link; the package ships resolved files", file.Name)
	case !info.Mode().IsRegular():
		return "", fmt.Errorf("runtime file %s is not a regular file", file.Name)
	case info.Size() != file.Bytes:
		return "", fmt.Errorf("runtime file %s is %d bytes, manifest says %d", file.Name, info.Size(), file.Bytes)
	}

	sum, err := SHA256(path)
	if err != nil {
		return "", err
	}
	if sum != file.SHA256 {
		return "", fmt.Errorf("runtime file %s sha256 %s, manifest says %s", file.Name, sum, file.SHA256)
	}
	return sum, nil
}

// SHA256 returns the SHA-256 of path's bytes, streaming so a large library
// does not have to fit in memory.
func SHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = file.Close() }()

	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", fmt.Errorf("hash %s: %w", path, err)
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// checkName keeps a manifest entry a plain file name, never a path.
func checkName(name string) error {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("runtime manifest file %q is not a plain name", name)
	}
	return nil
}
