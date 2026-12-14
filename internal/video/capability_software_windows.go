//go:build windows && amd64

package video

// availableMode reports the one presentation path compiled for this target.
//
// Windows amd64 presents through the software bitmap path by default. The
// Windows release gate still requires native GUI evidence; the code path is
// shared with the flagged Linux build so both stay on one implementation.
func availableMode() Mode {
	return ModeSoftware
}
