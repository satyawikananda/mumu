// Command linpackage verifies a Linux MyGo stage, writes the evidence document
// and the checksums a release needs.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"mumu/internal/linpackage"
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
	case "sums":
		return sums(args[1:])
	case "all":
		return all(args[1:])
	case "-h", "--help", "help":
		usage()
		return 0
	default:
		fmt.Fprintln(os.Stderr, "linpackage: unknown command", args[0])
		usage()
		return 2
	}
}

func verify(args []string) int {
	flags := flag.NewFlagSet("linpackage verify", flag.ContinueOnError)
	stage := flags.String("stage", "build/linux-amd64", "MyGo Linux stage")
	version := flags.String("version", "", "app version")
	exe := flags.String("exe", "mumu", "application executable")
	config := flags.String("config", "mygo.json", "mygo.json with the Linux dependency declarations")
	if err := flags.Parse(args); err != nil {
		return 2
	}

	report, err := linpackage.Verify(linpackage.Options{
		Stage:      *stage,
		Version:    *version,
		Executable: *exe,
		Config:     *config,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "linpackage:", err)
		return 1
	}
	path, err := linpackage.WriteReport(*stage, report)
	if err != nil {
		fmt.Fprintln(os.Stderr, "linpackage:", err)
		return 1
	}
	fmt.Fprintln(os.Stderr, "report written to", path)
	printChecks(report)
	if report.Failed() {
		return 1
	}
	return 0
}

func sums(args []string) int {
	flags := flag.NewFlagSet("linpackage sums", flag.ContinueOnError)
	stage := flags.String("stage", "build/linux-amd64", "MyGo Linux stage")
	files := flags.String("files", "", "comma separated paths relative to the stage")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	names := splitFiles(*files)
	if len(names) == 0 {
		fmt.Fprintln(os.Stderr, "linpackage: sums needs -files")
		return 2
	}
	path, err := linpackage.WriteChecksums(*stage, names...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "linpackage:", err)
		return 1
	}
	fmt.Fprintln(os.Stderr, "checksums written to", path)
	return 0
}

func all(args []string) int {
	flags := flag.NewFlagSet("linpackage all", flag.ContinueOnError)
	stage := flags.String("stage", "build/linux-amd64", "MyGo Linux stage")
	version := flags.String("version", "", "app version")
	exe := flags.String("exe", "mumu", "application executable")
	config := flags.String("config", "mygo.json", "mygo.json with the Linux dependency declarations")
	extra := flags.String("extra", "", "comma separated extra release files relative to the stage")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *version == "" {
		fmt.Fprintln(os.Stderr, "linpackage: all needs -version")
		return 2
	}

	report, err := linpackage.Verify(linpackage.Options{
		Stage:      *stage,
		Version:    *version,
		Executable: *exe,
		Config:     *config,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "linpackage:", err)
		return 1
	}
	printChecks(report)
	if report.Failed() {
		if path, writeErr := linpackage.WriteReport(*stage, report); writeErr == nil {
			fmt.Fprintln(os.Stderr, "report written to", path)
		}
		return 1
	}

	reportPath, err := linpackage.WriteReport(*stage, report)
	if err != nil {
		fmt.Fprintln(os.Stderr, "linpackage:", err)
		return 1
	}

	files, err := linpackage.ReleaseFiles(*stage, *exe)
	if err != nil {
		fmt.Fprintln(os.Stderr, "linpackage:", err)
		return 1
	}
	files = append(files, filepath.Base(reportPath))
	files = append(files, splitFiles(*extra)...)
	files = uniqueSorted(files)

	path, err := linpackage.WriteChecksums(*stage, files...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "linpackage:", err)
		return 1
	}
	fmt.Fprintln(os.Stderr, "checksums written to", path)
	for _, name := range files {
		fmt.Println(name)
	}
	return 0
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

func uniqueSorted(names []string) []string {
	slices.Sort(names)
	return slices.Compact(names)
}

func printChecks(report linpackage.Report) {
	for _, check := range report.Checks {
		fmt.Printf("%-18s %-5s %s\n", check.Name, check.Status, check.Detail)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `usage: linpackage <command> [flags]

commands:
  verify    inspect the MyGo Linux stage and write linux-artifact.json
  sums      write SHA256SUMS for the named stage files
  all       verify, write the evidence and checksum every release file
`)
}
