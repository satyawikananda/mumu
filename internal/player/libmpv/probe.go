//go:build (darwin && arm64) || ((windows || linux) && amd64)

package libmpv

import (
	mpv "github.com/gen2brain/go-mpv"
)

// Probe loads the resolved runtime and reports its client API without creating
// a player client. Diagnostics use it; the app still opens the runtime lazily
// on the first Play.
func Probe() (ProbeResult, error) {
	if err := openRuntime(); err != nil {
		return ProbeResult{}, err
	}

	library, version := mpv.RuntimeInfo()

	return ProbeResult{
		Library:        library,
		ClientAPIMajor: version >> 16,
		ClientAPIMinor: version & 0xffff,
	}, nil
}
