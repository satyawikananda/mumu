// Command winpackage verifies a Windows MyGo stage, makes the portable archive,
// and writes the evidence and checksums a release needs.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mumu/internal/winpackage"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		usage()
		return 2
	}

	switch args[0] {
	case "verify":
		return verify(args[1:])
	case "portable":
		return portable(args[1:])
	case "sums":
		return sums(args[1:])
	case "all":
		return all(args[1:])
	case "-h", "--help", "help":
		usage()
		return 0
	default:
		fmt.Fprintln(os.Stderr, "winpackage: unknown command", args[0])
		usage()
		return 2
	}
}

func verify(args []string) int {
	flags := flag.NewFlagSet("winpackage verify", flag.ContinueOnError)
	stage := flags.String("stage", "build/windows-amd64", "MyGo Windows stage")
	version := flags.String("version", "", "app version")
	exe := flags.String("exe", "Mumu.exe", "application executable")
	requireInstaller := flags.Bool("require-installer", true, "fail when the NSIS installer is missing")
	if err := flags.Parse(args); err != nil {
		return 2
	}

	report, err := winpackage.Verify(winpackage.Options{
		Stage:            *stage,
		Version:          *version,
		Executable:       *exe,
		RequireInstaller: *requireInstaller,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "winpackage:", err)
		return 1
	}
	if path, err := winpackage.WriteReport(*stage, report); err != nil {
		fmt.Fprintln(os.Stderr, "winpackage:", err)
		return 1
	} else {
		fmt.Fprintln(os.Stderr, "report written to", path)
	}
	printChecks(report)
	if report.Failed() {
		return 1
	}
	return 0
}

func portable(args []string) int {
	flags := flag.NewFlagSet("winpackage portable", flag.ContinueOnError)
	stage := flags.String("stage", "build/windows-amd64", "MyGo Windows stage")
	version := flags.String("version", "", "app version")
	out := flags.String("out", "", "portable archive path")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *version == "" {
		fmt.Fprintln(os.Stderr, "winpackage: portable needs -version")
		return 2
	}
	path := *out
	if path == "" {
		path = filepath.Join(*stage, winpackage.PortableName(*version))
	}

	artifact, err := winpackage.BuildPortable(*stage, path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "winpackage:", err)
		return 1
	}
	fmt.Printf("%s  %d bytes  %s\n", artifact.SHA256, artifact.Bytes, artifact.Path)
	return 0
}

func sums(args []string) int {
	flags := flag.NewFlagSet("winpackage sums", flag.ContinueOnError)
	stage := flags.String("stage", "build/windows-amd64", "MyGo Windows stage")
	files := flags.String("files", "", "comma separated paths relative to the stage")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	names := splitFiles(*files)
	if len(names) == 0 {
		fmt.Fprintln(os.Stderr, "winpackage: sums needs -files")
		return 2
	}
	path, err := winpackage.WriteChecksums(*stage, names...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "winpackage:", err)
		return 1
	}
	fmt.Fprintln(os.Stderr, "checksums written to", path)
	return 0
}

func all(args []string) int {
	flags := flag.NewFlagSet("winpackage all", flag.ContinueOnError)
	stage := flags.String("stage", "build/windows-amd64", "MyGo Windows stage")
	version := flags.String("version", "", "app version")
	exe := flags.String("exe", "Mumu.exe", "application executable")
	extra := flags.String("extra", "", "comma separated extra release files relative to the stage")
	installScript := flags.String("install-script", "packaging/windows/install.ps1", "install.ps1 asset to copy into the stage")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *version == "" {
		fmt.Fprintln(os.Stderr, "winpackage: all needs -version")
		return 2
	}
	if err := copyInstallScript(*stage, *installScript); err != nil {
		fmt.Fprintln(os.Stderr, "winpackage:", err)
		return 1
	}

	report, err := winpackage.Verify(winpackage.Options{
		Stage:                *stage,
		Version:              *version,
		Executable:           *exe,
		RequireInstaller:     true,
		RequireInstallScript: true,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "winpackage:", err)
		return 1
	}
	printChecks(report)
	if report.Failed() {
		if path, writeErr := winpackage.WriteReport(*stage, report); writeErr == nil {
			fmt.Fprintln(os.Stderr, "report written to", path)
		}
		return 1
	}

	portablePath := filepath.Join(*stage, winpackage.PortableName(*version))
	artifact, err := winpackage.BuildPortable(*stage, portablePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "winpackage:", err)
		return 1
	}
	report.Portable = &artifact

	reportPath, err := winpackage.WriteReport(*stage, report)
	if err != nil {
		fmt.Fprintln(os.Stderr, "winpackage:", err)
		return 1
	}

	files := append([]string{}, splitFiles(*extra)...)
	files = append(files, filepath.Base(portablePath), filepath.Base(reportPath))
	for _, name := range []string{"THIRD_PARTY_NOTICES.md", "install.ps1"} {
		if _, err := os.Stat(filepath.Join(*stage, name)); err == nil {
			files = append(files, name)
		}
	}
	installer, err := winpackage.FindInstaller(*stage)
	if err != nil {
		fmt.Fprintln(os.Stderr, "winpackage:", err)
		return 1
	}
	if installer == "" {
		fmt.Fprintln(os.Stderr, "winpackage: no installer to checksum")
		return 1
	}
	files = append(files, filepath.Base(installer))
	if sumsPath, err := winpackage.WriteChecksums(*stage, files...); err != nil {
		fmt.Fprintln(os.Stderr, "winpackage:", err)
		return 1
	} else {
		fmt.Fprintln(os.Stderr, "checksums written to", sumsPath)
	}

	fmt.Printf("%s  %d bytes  %s\n", artifact.SHA256, artifact.Bytes, artifact.Path)
	return 0
}

func copyInstallScript(stage, source string) error {
	target := filepath.Join(stage, "install.ps1")
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return fmt.Errorf("read install script: %w", err)
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return fmt.Errorf("write install script: %w", err)
	}
	return nil
}

func splitFiles(value string) []string {
	var names []string
	for _, name := range strings.Split(value, ",") {
		name = strings.TrimSpace(name)
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}

func printChecks(report winpackage.Report) {
	for _, check := range report.Checks {
		fmt.Printf("%-18s %-5s %s\n", check.Name, check.Status, check.Detail)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `usage: winpackage <command> [flags]

commands:
  verify    inspect the MyGo stage and write windows-artifact.json
  portable  write the Mumu/ portable archive with the portable marker
  sums      write SHA256SUMS for the named stage files
  all       verify, build the portable archive, write evidence and checksums
`)
}
