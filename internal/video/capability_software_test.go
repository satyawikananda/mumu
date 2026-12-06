//go:build (windows || linux) && amd64 && mumu_swpresent

package video

import "testing"

func TestAvailableSoftware(t *testing.T) {
	if got := Available(); got != ModeSoftware {
		t.Fatalf("Available() = %s, want software", got)
	}
}
