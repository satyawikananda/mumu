//go:build !(darwin && arm64) && !(windows && amd64) && !(linux && amd64 && mumu_swpresent)

package video

import "testing"

func TestAvailableUnsupported(t *testing.T) {
	if got := Available(); got != ModeUnsupported {
		t.Fatalf("Available() = %s, want unsupported", got)
	}
}

func TestModeString(t *testing.T) {
	if got := ModeSoftware.String(); got != "software" {
		t.Fatalf("ModeSoftware.String() = %q, want software", got)
	}
}
