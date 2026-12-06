//go:build !(darwin && arm64)

package video

// availableMode reports the one presentation path compiled for this target.
func availableMode() Mode {
	return ModeUnsupported
}
