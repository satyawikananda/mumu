//go:build !((darwin && arm64) || ((windows || linux) && amd64))

package libmpv

import (
	"fmt"

	"mumu/internal/player"
)

// Probe reports that this build has no libmpv adapter.
func Probe() (ProbeResult, error) {
	return ProbeResult{}, fmt.Errorf("%w: %w", player.ErrRuntimeUnavailable, ErrUnavailable)
}
