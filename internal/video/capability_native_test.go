//go:build darwin && arm64

package video

import "testing"

func TestAvailableNative(t *testing.T) {
	if got := Available(); got != ModeNative {
		t.Fatalf("Available() = %s, want native", got)
	}
}

func TestModeString(t *testing.T) {
	for _, tc := range []struct {
		mode Mode
		want string
	}{
		{mode: ModeUnsupported, want: "unsupported"},
		{mode: ModeNative, want: "native"},
		{mode: ModeSoftware, want: "software"},
	} {
		if got := tc.mode.String(); got != tc.want {
			t.Fatalf("Mode(%d).String() = %q, want %q", tc.mode, got, tc.want)
		}
	}
}
