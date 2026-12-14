//go:build windows && amd64

package video

import "testing"

func TestAvailableSoftwareWindowsDefault(t *testing.T) {
	if got := Available(); got != ModeSoftware {
		t.Fatalf("Available() = %s, want software", got)
	}
}
