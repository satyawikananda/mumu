//go:build !(darwin && arm64) && !(windows && amd64) && !(linux && amd64 && mumu_swpresent)

package video

// availableMode reports the one presentation path compiled for this target.
func availableMode() Mode {
	return ModeUnsupported
}
