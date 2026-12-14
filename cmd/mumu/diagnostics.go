package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"

	"mumu/internal/diagnostics"
	"mumu/internal/player/libmpv"
	"mumu/internal/storage"
	"mumu/internal/video"
)

func runDiagnostics(args []string, portable bool) int {
	flags := flag.NewFlagSet("mumu --diagnostics", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	jsonPath := flags.String("json", "", "write the report to this path, or - for stdout")
	_ = flags.Bool("debug", false, "kept for CLI compatibility; logging is configured at startup")
	if err := flags.Parse(args); err != nil {
		fmt.Fprintln(os.Stderr, "mumu --diagnostics:", err)
		return 2
	}

	report := diagnostics.Collect(context.Background(), diagnosticConfig(portable))

	path := *jsonPath
	if path == "" {
		dir := report.Paths.Logs
		if dir == "" {
			dir = os.TempDir()
		}
		path = filepath.Join(dir, "diagnostics.json")
	}
	if err := diagnostics.Write(path, report); err != nil {
		fmt.Fprintln(os.Stderr, "mumu --diagnostics:", err)
		return 1
	}
	if path != "-" {
		fmt.Fprintln(os.Stderr, "diagnostics written to", path)
	}

	return diagnostics.ExitCode(report)
}

func diagnosticConfig(portable bool) diagnostics.Config {
	exe, _ := os.Executable()
	resources, _ := mygo.App.Path(mygo.PathResources)
	userData, _ := mygo.App.Path(mygo.PathUserData)
	logs, _ := mygo.App.Path(mygo.PathLogs)

	cfg := diagnostics.Config{
		Version:      mygo.App.Version(),
		GOOS:         runtime.GOOS,
		GOARCH:       runtime.GOARCH,
		Executable:   exe,
		Resources:    resources,
		UserData:     userData,
		Logs:         logs,
		Portable:     portable,
		Presentation: video.Available().String(),
		ProbeStore: func(ctx context.Context, path string) error {
			store, err := storage.Open(ctx, path)
			if store != nil {
				_ = store.Close()
			}
			return err
		},
	}
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	if diagnostics.RuntimeSupported(runtime.GOOS, runtime.GOARCH) {
		cfg.ProbeRuntime = func() (diagnostics.RuntimeInfo, error) {
			probe, err := libmpv.Probe()
			if err != nil {
				return diagnostics.RuntimeInfo{}, err
			}
			return diagnostics.RuntimeInfo{
				Library:        probe.Library,
				ClientAPIMajor: probe.ClientAPIMajor,
				ClientAPIMinor: probe.ClientAPIMinor,
			}, nil
		}
	}

	return cfg
}
