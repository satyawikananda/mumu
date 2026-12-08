package video

import (
	"fmt"
	"image"
	"math"
	"sync"
	"sync/atomic"

	"mumu/internal/player"
	"mumu/internal/video/sw"
)

// SoftwareConfig controls one bitmap software presentation.
//
// Width and Height are the initial render size. MaxWidth and MaxHeight cap a
// later source-size change; zero means no cap. Publish runs one frame
// publication on the UI thread and reports whether it was queued. Frame is
// called on that thread with RGBA pixels that stay valid until the next Frame
// call. Generation, when set, stamps frames with the active playback
// generation so stale pictures can be dropped.
type SoftwareConfig struct {
	Width      int
	Height     int
	MaxWidth   int
	MaxHeight  int
	Publish    func(func()) bool
	Frame      func(*image.RGBA)
	Generation func() uint64
}

// softwareSurface presents decoded frames through a UI bitmap instead of a
// native window view.
//
// The render loop and buffer ownership stay in internal/video/sw. This adapter
// adds the main-thread handoff, bounded frame lifetime, visibility and source
// resizing. It never owns a second player or stream.
type softwareSurface struct {
	presenter *sw.Presenter
	publish   func(func()) bool
	frame     func(*image.RGBA)
	stale     func(uint64) bool

	maxWidth, maxHeight int

	visible atomic.Bool
	queued  atomic.Bool
	closing atomic.Bool

	stop      chan struct{}
	done      chan struct{}
	stopOnce  sync.Once
	closeOnce sync.Once

	frameMu       sync.Mutex
	mu            sync.Mutex
	pending       *sw.Frame
	held          *sw.Frame
	width, height int
}

var _ Surface = (*softwareSurface)(nil)
var _ RenderSizer = (*softwareSurface)(nil)

// NewSoftware creates the one software render context and starts its bounded
// frame pump. The caller creates the bitmap and must Close this surface before
// closing the player engine.
func NewSoftware(renderer player.SoftwareRenderer, cfg SoftwareConfig) (Surface, error) {
	if renderer == nil {
		return nil, fmt.Errorf("%w: nil software renderer", player.ErrInvalid)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, fmt.Errorf("%w: software render size %dx%d", player.ErrInvalid, cfg.Width, cfg.Height)
	}
	if cfg.Publish == nil {
		return nil, fmt.Errorf("%w: nil frame publisher", player.ErrInvalid)
	}
	if cfg.Frame == nil {
		return nil, fmt.Errorf("%w: nil frame sink", player.ErrInvalid)
	}

	width, height := capRenderSize(cfg.Width, cfg.Height, cfg.MaxWidth, cfg.MaxHeight)
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("%w: software render size %dx%d", player.ErrInvalid, cfg.Width, cfg.Height)
	}

	presenter, err := sw.New(renderer, sw.Config{
		Width:      width,
		Height:     height,
		Generation: cfg.Generation,
	})
	if err != nil {
		return nil, err
	}

	surface := &softwareSurface{
		presenter: presenter,
		publish:   cfg.Publish,
		frame:     cfg.Frame,
		maxWidth:  cfg.MaxWidth,
		maxHeight: cfg.MaxHeight,
		stop:      make(chan struct{}),
		done:      make(chan struct{}),
		width:     width,
		height:    height,
	}
	if cfg.Generation != nil {
		surface.stale = func(generation uint64) bool {
			return generation != cfg.Generation()
		}
	}
	go surface.pump()

	return surface, nil
}

// Attach makes the bitmap presentation visible. The native handle and frame
// are ignored because the UI lays out the bitmap itself.
func (s *softwareSurface) Attach(uintptr, Rect) error {
	if s.closing.Load() {
		return ErrClosed
	}
	s.visible.Store(true)

	return nil
}

// Detach stops publishing frames but keeps the presenter, render context and
// playback session alive. A later Attach resumes from the next rendered frame.
func (s *softwareSurface) Detach() error {
	s.visible.Store(false)

	// Wait for a publication that already passed the visibility check, then
	// drop the next queued frame. A frame handed to the UI before Detach is
	// still allowed to complete, but no new one may start after Detach
	// returns.
	s.frameMu.Lock()
	s.dropPending()
	s.frameMu.Unlock()

	return nil
}

// SetFrame is a no-op: the UI fits the bitmap into the page's video box.
func (s *softwareSurface) SetFrame(Rect) error {
	if s.closing.Load() {
		return ErrClosed
	}

	return nil
}

// Size returns the current render size in pixels.
func (s *softwareSurface) Size() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.width, s.height
}

// NativeViewHandle reports no native view; the bitmap lives in the UI tree.
func (s *softwareSurface) NativeViewHandle() uintptr {
	return 0
}

// SyncDrawable is a no-op for a bitmap presentation.
func (s *softwareSurface) SyncDrawable() error {
	if s.closing.Load() {
		return ErrClosed
	}

	return nil
}

// SetRenderSize follows the decoded source size, capped by the configured
// maximum. It never upscales a smaller source.
func (s *softwareSurface) SetRenderSize(width, height int) error {
	if s.closing.Load() {
		return ErrClosed
	}
	if width <= 0 || height <= 0 {
		return fmt.Errorf("%w: software render size %dx%d", player.ErrInvalid, width, height)
	}

	targetWidth, targetHeight := capRenderSize(width, height, s.maxWidth, s.maxHeight)
	if targetWidth <= 0 || targetHeight <= 0 {
		return fmt.Errorf("%w: software render size %dx%d", player.ErrInvalid, width, height)
	}

	s.mu.Lock()
	unchanged := targetWidth == s.width && targetHeight == s.height
	if !unchanged {
		s.width, s.height = targetWidth, targetHeight
	}
	s.mu.Unlock()
	if unchanged {
		return nil
	}

	return s.presenter.Resize(targetWidth, targetHeight)
}

// Errors reports renderer failures and closes when the render loop stops.
func (s *softwareSurface) Errors() <-chan error {
	return s.presenter.Errors()
}

// Close stops the render loop and releases any frame the UI no longer needs.
// It must run before the engine closes.
func (s *softwareSurface) Close() {
	s.closeOnce.Do(func() {
		s.closing.Store(true)
		s.stopOnce.Do(func() { close(s.stop) })
		_ = s.presenter.Close()
		<-s.done

		s.frameMu.Lock()
		defer s.frameMu.Unlock()

		s.mu.Lock()
		pending, held := s.pending, s.held
		s.pending, s.held = nil, nil
		s.mu.Unlock()

		if pending != nil {
			pending.Release()
		}
		if held != nil {
			held.Release()
		}
	})
}

func (s *softwareSurface) pump() {
	defer close(s.done)

	for {
		select {
		case <-s.stop:
			s.discard()
			return
		case frame, ok := <-s.presenter.Frames():
			if !ok {
				s.discard()
				return
			}
			if s.closing.Load() || !s.visible.Load() {
				frame.Release()
				continue
			}
			s.store(frame)
			s.post()
		}
	}
}

func (s *softwareSurface) store(frame *sw.Frame) {
	s.mu.Lock()
	previous := s.pending
	s.pending = frame
	s.mu.Unlock()

	if previous != nil {
		previous.Release()
	}
}

func (s *softwareSurface) post() {
	if s.queued.Swap(true) {
		return
	}
	if s.publish(func() { s.publishPending() }) {
		return
	}

	s.queued.Store(false)
	s.dropPending()
}

func (s *softwareSurface) publishPending() {
	s.frameMu.Lock()
	defer s.frameMu.Unlock()

	s.queued.Store(false)

	s.mu.Lock()
	frame := s.pending
	s.pending = nil
	held := s.held
	s.held = nil
	s.mu.Unlock()

	if s.closing.Load() {
		if frame != nil {
			frame.Release()
		}
		if held != nil {
			held.Release()
		}

		return
	}
	if frame == nil {
		s.restoreHeld(held)

		return
	}
	if !s.visible.Load() || s.isStale(frame) {
		frame.Release()
		s.restoreHeld(held)

		return
	}

	rgba := image.RGBA{
		Pix:    frame.Pixels,
		Stride: frame.Stride,
		Rect:   image.Rect(0, 0, frame.Width, frame.Height),
	}
	s.frame(&rgba)
	if held != nil {
		held.Release()
	}

	s.mu.Lock()
	s.held = frame
	s.mu.Unlock()
}

func (s *softwareSurface) restoreHeld(frame *sw.Frame) {
	if frame == nil {
		return
	}

	s.mu.Lock()
	s.held = frame
	s.mu.Unlock()
}

func (s *softwareSurface) isStale(frame *sw.Frame) bool {
	return s.stale != nil && frame.Generation != 0 && s.stale(frame.Generation)
}

func (s *softwareSurface) dropPending() {
	s.mu.Lock()
	frame := s.pending
	s.pending = nil
	s.mu.Unlock()

	if frame != nil {
		frame.Release()
	}
}

func (s *softwareSurface) discard() {
	s.mu.Lock()
	pending, held := s.pending, s.held
	s.pending, s.held = nil, nil
	s.mu.Unlock()

	if pending != nil {
		pending.Release()
	}
	if held != nil {
		held.Release()
	}
}

// capRenderSize scales width and height down into the maximum box, preserving
// aspect ratio. It never upscales; zero maximums mean no cap. The result uses
// even dimensions so the RGBA row stride stays aligned for common decoders.
func capRenderSize(width, height, maxWidth, maxHeight int) (int, int) {
	if width <= 0 || height <= 0 {
		return 0, 0
	}

	scale := 1.0
	if maxWidth > 0 {
		scale = min(scale, float64(maxWidth)/float64(width))
	}
	if maxHeight > 0 {
		scale = min(scale, float64(maxHeight)/float64(height))
	}

	targetWidth := roundEven(float64(width) * scale)
	targetHeight := roundEven(float64(height) * scale)

	return max(targetWidth, 2), max(targetHeight, 2)
}

func roundEven(value float64) int {
	return max(int(math.Round(value/2))*2, 2)
}
