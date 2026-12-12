// Package localpath converts user-supplied file URLs to host filesystem paths.
package localpath

import (
	"net/url"
	"strings"
)

// FromFileURL converts a parsed file URL to a host filesystem path. Windows
// drive URLs use /C:/path and UNC URLs use a host, so both need conversion
// before filepath.Abs sees them. Other platforms use the URL path as it is.
func FromFileURL(location *url.URL, goos string) string {
	if location == nil {
		return ""
	}

	host, path := location.Host, location.Path
	if goos == "windows" {
		toWindowsPath := func(value string) string {
			return strings.ReplaceAll(value, "/", `\`)
		}
		if len(host) == 2 && host[1] == ':' {
			return toWindowsPath(host + path)
		}
		if host != "" {
			return `\\` + host + toWindowsPath(path)
		}
		if len(path) >= 3 && path[0] == '/' && path[2] == ':' {
			path = path[1:]
		}

		return toWindowsPath(path)
	}

	return path
}
