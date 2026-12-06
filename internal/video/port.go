package video

import (
	"errors"
	"math"

	"mumu/internal/player"
)

// Mode reports how this build can present video.
type Mode uint8

const (
	// ModeUnsupported reports a build without a video presentation path.
	ModeUnsupported Mode = iota
	// ModeNative reports a build with a retained native video surface.
	ModeNative
	// ModeSoftware reports a build that publishes decoded RGBA frames into a
	// UI bitmap.
	ModeSoftware
)

// String returns a stable label for logs and tests.
func (m Mode) String() string {
	switch m {
	case ModeNative:
		return "native"
	case ModeSoftware:
		return "software"
	default:
		return "unsupported"
	}
}

// Surface errors.
var (
	// ErrUnsupported reports a platform without a video presentation path.
	ErrUnsupported = errors.New("video: video presentation is unsupported on this platform")
	// ErrPresentation reports that the selected presentation path could not
	// start. The caller must treat the session as failed instead of playing
	// audio without a picture.
	ErrPresentation = errors.New("video: presentation could not start")
	// ErrNotMainThread reports a surface call from another goroutine. Native
	// widget work must run on the main thread.
	ErrNotMainThread = errors.New("video: native surface must be used from the main thread")
	// ErrClosed reports use after Close.
	ErrClosed = errors.New("video: surface is closed")
	// ErrNoContentView reports a window handle without a content view, which
	// can happen when the window is already closing.
	ErrNoContentView = errors.New("video: window has no content view")
	// ErrNotAttached reports SetFrame before Attach or while the surface is
	// detached.
	ErrNotAttached = errors.New("video: surface is not attached to a window")
)

// Rect is a rectangle in window device-independent pixels, the points AppKit
// lays out in. X and Y are the top-left origin of the window's content view,
// measured downwards; the platform adapter converts to AppKit's bottom-left
// coordinate space.
type Rect struct {
	X, Y, W, H float32
}

// Surface presents one player session's video.
//
// A build provides at most one implementation: a retained native view or a UI
// bitmap. It is not a second player: the same engine, stream and decoder keep
// running, so Watch and PiP reuse the same surface and session.
//
// Threading contract: New, Attach, Detach, SetFrame, SyncDrawable and Close
// must run on the main thread. Errors reports renderer failures from the
// render thread and closes when the render thread stops. Close is idempotent
// and must run before the player engine closes, otherwise the render context
// is freed too late.
type Surface interface {
	// Attach makes the surface visible in window and applies frame. The window
	// is a native window handle; a bitmap surface ignores it because the UI
	// page owns layout. frame is in window DIPs. A native surface clears and
	// rebinds the drawable, so Attach is safe on a re-shown window and after
	// Detach: it reuses the same view, context and render context.
	Attach(window uintptr, frame Rect) error
	// Detach stops presentation but keeps the surface, its render context and
	// the playback session alive, so a later Attach resumes without a stream
	// reload or a new render context. A native drawable becomes zero-sized and
	// skips frames; a bitmap stops publishing. Detach is idempotent, and a
	// no-op before the first Attach.
	Detach() error
	// SetFrame resizes the attached presentation. A native surface updates its
	// drawable immediately; a bitmap surface is a no-op because the UI fits
	// the bitmap into the page. It returns ErrNotAttached before Attach or
	// while detached where the implementation has a native drawable.
	SetFrame(frame Rect) error
	// Size returns the current render size in pixels. A detached native
	// surface reports 0, 0; a bitmap surface keeps its render size.
	Size() (width, height int)
	// NativeViewHandle returns the platform view that shows the frames, an
	// NSView on macOS, or 0 for a bitmap surface, a platform without a native
	// adapter, or after Close. A UI host shows that view as a native element
	// (ui.NativeView), so MyGo draws its chrome above live video instead of the
	// view covering it. Main thread only. The caller must not release the
	// handle: the surface owns it until Close.
	NativeViewHandle() uintptr
	// SyncDrawable reads a hosted native view's current bounds, refreshes the
	// drawable size and asks the render thread for one redraw. A bitmap surface
	// is a no-op. A host that lays the view out itself calls it after a resize,
	// a scale change or a move between windows, because Attach is not the one
	// applying frames then. It returns ErrClosed after Close.
	SyncDrawable() error
	// Errors reports renderer failures. It closes when the render thread stops.
	Errors() <-chan error
	// Close stops the render thread and releases the presentation resources. It
	// is idempotent and must run on the main thread.
	Close()
}

// New creates the native surface and its render thread.
//
// It fails with player.ErrRenderDisabled when the engine cannot render, and
// with ErrUnsupported on platforms without a native adapter. The caller must
// Close the surface before closing the player engine.
func New(renderer player.Renderer) (Surface, error) {
	return newSurface(renderer)
}

// Available reports how this build can present video. Callers use it to choose
// the engine's video output before creating the engine, because "libmpv" is
// only meaningful with a presentation path.
func Available() Mode {
	return availableMode()
}

// RenderSizer is implemented by a surface whose render size follows the
// decoded source instead of a native window box.
type RenderSizer interface {
	// SetRenderSize changes the render size. Implementations clamp the size to
	// their configured limits and are idempotent for an unchanged size.
	SetRenderSize(width, height int) error
}

// Fit returns the largest rectangle of the given aspect ratio centred in area.
// The app uses it to letterbox video inside a content area; mpv keeps its own
// aspect handling inside the returned frame.
func Fit(area Rect, aspect float64) Rect {
	if area.W <= 0 || area.H <= 0 || aspect <= 0 || math.IsNaN(aspect) || math.IsInf(aspect, 0) {
		return Rect{}
	}

	width := area.W
	height := float32(float64(width) / aspect)
	if height > area.H {
		height = area.H
		width = float32(float64(height) * aspect)
	}

	return Rect{
		X: area.X + (area.W-width)/2,
		Y: area.Y + (area.H-height)/2,
		W: width,
		H: height,
	}
}

// PixelSize converts a frame in DIPs to the backing-pixel drawable size. A
// non-positive frame or a non-positive scale yields no drawable, and the caller
// must skip rendering instead of guessing a size.
func PixelSize(frame Rect, scale float32) (int, int) {
	if frame.W <= 0 || frame.H <= 0 {
		return 0, 0
	}
	if scale <= 0 {
		scale = 1
	}

	width := int(math.Round(float64(frame.W * scale)))
	height := int(math.Round(float64(frame.H * scale)))

	return max(width, 1), max(height, 1)
}

// originY converts a DIP y coordinate to AppKit's bottom-left frame origin.
func originY(frame Rect, containerHeight float32, flipped bool) float32 {
	if flipped {
		return frame.Y
	}

	return containerHeight - frame.Y - frame.H
}
