//go:build (windows || linux) && amd64 && mumu_swpresent

package video

// availableMode reports the one presentation path compiled for this target.
//
// The software path is opt-in with the mumu_swpresent build tag until the #55
// target evidence is recorded. Default Windows/Linux builds keep refusing
// playback.
func availableMode() Mode {
	return ModeSoftware
}
