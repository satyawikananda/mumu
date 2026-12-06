package player

// SoftwareRenderer creates the one software render context that converts an
// engine's decoded frames into CPU pixels.
//
// A SoftwareRenderer reuses the existing client and decoder. Creating the
// context must never create a second player, a second stream load or an
// external process.
//
// Rendering a frame is independent of a windowing system, so the caller owns
// presentation: it copies or publishes the pixels to a UI toolkit. The port
// keeps libmpv and its pixel formats out of the UI and out of the app.
type SoftwareRenderer interface {
	// NewSoftwareRenderContext creates the context. It fails with
	// ErrRenderDisabled when the engine was not configured with the libmpv
	// video output, and with ErrRenderActive for a second context.
	NewSoftwareRenderContext() (SoftwareFrameRenderer, error)
}

// SoftwareFrameRenderer renders the current frame into caller-owned RGBA
// pixels.
//
// Threading contract:
//
//   - NewSoftwareRenderContext, SetUpdateCallback, Update, RenderRGBA and Free
//     may run on any goroutine, but must not run concurrently. Use one
//     dedicated render goroutine.
//   - fn is invoked by an engine-owned thread and may only signal another
//     goroutine over a bounded channel. It must not call the engine, the
//     renderer or the UI.
//   - RenderRGBA writes premultiplied RGBA with opaque alpha. The caller must
//     not modify dst while the call runs and may reuse it afterwards.
//   - Free is idempotent and must run before the engine is closed.
type SoftwareFrameRenderer interface {
	SetUpdateCallback(fn func())
	Update() bool
	RenderRGBA(width, height, stride int, dst []byte) error
	Free()
}
