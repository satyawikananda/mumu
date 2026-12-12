package localpath

import (
	"net/url"
	"testing"
)

func TestFromFileURL(t *testing.T) {
	for _, tc := range []struct {
		name     string
		goos     string
		location *url.URL
		want     string
	}{
		{name: "nil", goos: "windows"},
		{name: "windows drive", goos: "windows", location: &url.URL{Path: "/C:/tmp/list.m3u8"}, want: `C:\tmp\list.m3u8`},
		{name: "windows drive host", goos: "windows", location: &url.URL{Host: "C:", Path: "/tmp/list.m3u8"}, want: `C:\tmp\list.m3u8`},
		{name: "windows unc", goos: "windows", location: &url.URL{Host: "server", Path: "/share/list.m3u8"}, want: `\\server\share\list.m3u8`},
		{name: "windows spaces", goos: "windows", location: &url.URL{Path: "/C:/My Playlists/list.m3u8"}, want: `C:\My Playlists\list.m3u8`},
		{name: "darwin", goos: "darwin", location: &url.URL{Path: "/tmp/list.m3u8"}, want: "/tmp/list.m3u8"},
		{name: "linux", goos: "linux", location: &url.URL{Path: "/tmp/list.m3u8"}, want: "/tmp/list.m3u8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := FromFileURL(tc.location, tc.goos); got != tc.want {
				t.Fatalf("path = %q, want %q", got, tc.want)
			}
		})
	}
}
