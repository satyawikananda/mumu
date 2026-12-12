package linpackage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"mumu/internal/mpvmanifest"
)

// WriteReport records report in the stage as linux-artifact.json.
func WriteReport(stage string, report Report) (string, error) {
	root, err := cleanStage(stage)
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode report: %w", err)
	}
	data = append(data, '\n')

	path := filepath.Join(root, ReportName)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("write report: %w", err)
	}
	return path, nil
}

// WriteChecksums writes SHA256SUMS for names in the stage, in the format
// sha256sum -c reads. Repeating a name is an error.
func WriteChecksums(stage string, names ...string) (string, error) {
	root, err := cleanStage(stage)
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", fmt.Errorf("linpackage: no files to checksum")
	}

	sorted := slices.Clone(names)
	slices.Sort(sorted)
	for index, name := range sorted {
		if index > 0 && sorted[index-1] == name {
			return "", fmt.Errorf("linpackage: %s is checksummed twice", name)
		}
	}

	var sums strings.Builder
	for _, name := range sorted {
		path, err := within(root, name)
		if err != nil {
			return "", err
		}
		sum, err := mpvmanifest.SHA256(path)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&sums, "%s  %s\n", sum, name)
	}

	path := filepath.Join(root, ChecksumName)
	if err := os.WriteFile(path, []byte(sums.String()), 0o644); err != nil {
		return "", fmt.Errorf("write %s: %w", ChecksumName, err)
	}
	return path, nil
}

func within(root, name string) (string, error) {
	if name == "" || filepath.IsAbs(name) {
		return "", fmt.Errorf("linpackage: %q is not a stage-relative file", name)
	}
	cleaned := filepath.Clean(name)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("linpackage: %q leaves the stage", name)
	}
	return filepath.Join(root, cleaned), nil
}
