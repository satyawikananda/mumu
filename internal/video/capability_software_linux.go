//go:build linux && amd64 && mumu_swpresent

package video

// availableMode reports the one presentation path compiled for this target.
//
// Linux keeps the software path opt-in with the mumu_swpresent build tag until
// its own desktop QA is recorded. Windows amd64 is the default target; do not
// widen this constraint without that evidence.
func availableMode() Mode {
	return ModeSoftware
}
