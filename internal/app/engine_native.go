//go:build (darwin && arm64) || ((windows || linux) && amd64)

package app

import (
	"mumu/internal/player"
	"mumu/internal/player/libmpv"
	"mumu/internal/video"
)

// newPlaybackEngine builds the real libmpv engine, or reports why it cannot.
// The runtime is opened here, on the first Play, never at launch. The volume is
// the effective launch volume: libmpv's own zero would otherwise play silently
// while the page shows a different number.
//
// Software presentation renders CPU frames, so it keeps hardware decoding off:
// the spike and its target checks used the software decode path, and a
// hardware-decoded frame has no verified conversion to RenderSW.
func newPlaybackEngine(videoOutput string, volume int) (player.Engine, error) {
	hardwareDecoding := ""
	if video.Available() == video.ModeSoftware {
		hardwareDecoding = "no"
	}

	return libmpv.New(libmpv.Config{
		VideoOutput:       videoOutput,
		HardwareDecoding:  hardwareDecoding,
		Volume:            volume,
		Muted:             false,
		BlockPrivateMedia: true,
	})
}
