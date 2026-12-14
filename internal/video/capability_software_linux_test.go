//go:build linux && amd64 && mumu_swpresent

package video

import "testing"

func TestAvailableSoftwareLinuxTagged(t *testing.T) {
	if got := Available(); got != ModeSoftware {
		t.Fatalf("Available() = %s, want software", got)
	}
}
