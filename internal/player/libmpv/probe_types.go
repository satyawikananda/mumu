package libmpv

// ProbeResult reports the runtime a probe loaded.
type ProbeResult struct {
	Library        string
	ClientAPIMajor uint64
	ClientAPIMinor uint64
}
