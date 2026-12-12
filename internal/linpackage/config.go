package linpackage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// config is the part of mygo.json the release check reads.
type config struct {
	Linux struct {
		WebView *bool         `json:"webview"`
		Depends configDepends `json:"depends"`
	} `json:"linux"`
}

type configDepends struct {
	Deb  []string `json:"deb"`
	RPM  []string `json:"rpm"`
	Arch []string `json:"arch"`
}

// systemLibrary maps the soname of a system library the bundle needs to the
// package that provides it in each format. glibc and the dynamic loader need no
// declaration.
type systemLibrary struct {
	Deb  []string
	RPM  []string
	Arch []string
}

func (l systemLibrary) declared() bool {
	return len(l.Deb)+len(l.RPM)+len(l.Arch) > 0
}

var systemLibraries = map[string]systemLibrary{
	"ld-linux-x86-64.so.2": {},
	"libc.so.6":            {},
	"libm.so.6":            {},
	"libdl.so.2":           {},
	"libpthread.so.0":      {},
	"librt.so.1":           {},
	"libgcc_s.so.1": {
		Deb:  []string{"libgcc-s1"},
		RPM:  []string{"libgcc_s.so.1()(64bit)"},
		Arch: []string{"gcc-libs"},
	},
	"libstdc++.so.6": {
		Deb:  []string{"libstdc++6"},
		RPM:  []string{"libstdc++.so.6()(64bit)"},
		Arch: []string{"gcc-libs"},
	},
	"libasound.so.2": {
		Deb:  []string{"libasound2", "libasound2t64"},
		RPM:  []string{"libasound.so.2()(64bit)"},
		Arch: []string{"alsa-lib"},
	},
	"libpulse.so.0": {
		Deb:  []string{"libpulse0"},
		RPM:  []string{"libpulse.so.0()(64bit)"},
		Arch: []string{"libpulse"},
	},
	"libssl.so.3": {
		Deb:  []string{"libssl3", "libssl3t64"},
		RPM:  []string{"libssl.so.3()(64bit)"},
		Arch: []string{"openssl"},
	},
	"libcrypto.so.3": {
		Deb:  []string{"libssl3", "libssl3t64"},
		RPM:  []string{"libcrypto.so.3()(64bit)"},
		Arch: []string{"openssl"},
	},
	"libfontconfig.so.1": {
		Deb:  []string{"libfontconfig1"},
		RPM:  []string{"libfontconfig.so.1()(64bit)"},
		Arch: []string{"fontconfig"},
	},
	"libz.so.1": {
		Deb:  []string{"zlib1g"},
		RPM:  []string{"libz.so.1()(64bit)"},
		Arch: []string{"zlib"},
	},
}

func isSystemLibrary(soname string) bool {
	_, ok := systemLibraries[soname]
	return ok
}

// loadConfig reads mygo.json when path is set.
func loadConfig(path string) (*config, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}

	var parsed config
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &parsed, nil
}

// validateWebView requires the native UI declaration: without it MyGo would
// make the packages depend on WebKitGTK, which the app never loads.
func (c *config) validateWebView() error {
	switch {
	case c.Linux.WebView == nil:
		return errors.New("linux.webview is not set; a native UI app must set it to false")
	case *c.Linux.WebView:
		return errors.New("linux.webview is true; this app shows no web page and must set it to false")
	}
	return nil
}

// declares reports whether the configuration names one of allowed for format.
func (c *config) declares(format string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	declared := c.tokens(format)
	for _, want := range allowed {
		for _, have := range declared {
			if have == want {
				return true
			}
		}
	}
	return false
}

// tokens returns the package names linux.depends declares for format, with
// alternatives, versions and architectures reduced to the bare name.
func (c *config) tokens(format string) []string {
	var entries []string
	switch format {
	case "deb":
		entries = c.Linux.Depends.Deb
	case "rpm":
		entries = c.Linux.Depends.RPM
	case "arch":
		entries = c.Linux.Depends.Arch
	}

	var tokens []string
	for _, entry := range entries {
		for alternative := range strings.SplitSeq(entry, "|") {
			token := strings.TrimSpace(alternative)
			if format == "deb" {
				token, _, _ = strings.Cut(token, " ")
				token, _, _ = strings.Cut(token, "(")
				token, _, _ = strings.Cut(token, ":")
			}
			if token != "" {
				tokens = append(tokens, token)
			}
		}
	}
	return tokens
}
