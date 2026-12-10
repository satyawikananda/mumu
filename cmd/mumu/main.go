// Command mumu runs the native TV player.
package main

import (
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/egoist/mygo"

	"mumu/internal/app"
	"mumu/internal/logging"
)

func main() {
	os.Exit(run())
}

func run() int {
	debug := hasArg(os.Args[1:], "--debug")

	portable, err := app.ConfigurePortablePaths()
	if err != nil {
		reportFatal(err, "")
		return 1
	}

	logsDir, pathErr := mygo.App.Path(mygo.PathLogs)
	if pathErr != nil {
		logsDir = ""
	}
	logSetup, err := logging.Open(logsDir)
	if err != nil {
		logSetup, _ = logging.Open("")
	}
	defer func() { _ = logSetup.Close() }()

	slog.SetDefault(slog.New(logSetup.Handler(debug)))
	if pathErr != nil {
		slog.Warn("log directory unavailable", "error", pathErr)
	}
	if portable {
		if dataDir, err := mygo.App.Path(mygo.PathUserData); err == nil {
			slog.Debug("portable mode enabled", "data_dir", dataDir)
		}
	}

	if len(os.Args) > 1 && os.Args[1] == "--diagnostics" {
		return runDiagnostics(os.Args[2:], portable)
	}

	if err := app.New().Run(); err != nil {
		slog.Error("mumu startup failed", "error", err, "log", logSetup.Path())
		reportFatal(err, logSetup.Path())
		return 1
	}

	return 0
}

func hasArg(args []string, name string) bool {
	for _, arg := range args {
		if arg == name || strings.HasPrefix(arg, name+"=") {
			return true
		}
	}
	return false
}

func reportFatal(err error, logPath string) {
	fmt.Fprintln(os.Stderr, err)
	showFatal(err, logPath)
}
