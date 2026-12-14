package video

import (
	"errors"
	"image"
	"sync"
	"testing"
	"time"

	"mumu/internal/player"
	"mumu/internal/video/sw"
)

type softwareTestRenderer struct {
	render *softwareTestFrames
	err    error
}

func (r *softwareTestRenderer) NewSoftwareRenderContext() (player.SoftwareFrameRenderer, error) {
	if r.err != nil {
		return nil, r.err
	}

	return r.render, nil
}

type softwareTestFrames struct {
	mu       sync.Mutex
	updates  bool
	callback func()
	renders  int
	frees    int
	err      error
}

func (f *softwareTestFrames) SetUpdateCallback(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.callback = fn
}

func (f *softwareTestFrames) Update() bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.updates
}

func (f *softwareTestFrames) RenderRGBA(width, height, _ int, dst []byte) error {
	f.mu.Lock()
	err := f.err
	f.renders++
	f.mu.Unlock()

	if err != nil {
		return err
	}

	for y := range height {
		for x := range width {
			offset := y*width*4 + x*4
			dst[offset], dst[offset+1], dst[offset+2], dst[offset+3] = 0x10, 0x20, 0x30, 0xFF
		}
	}

	return nil
}

func (f *softwareTestFrames) Free() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.frees++
}

func (f *softwareTestFrames) signal() {
	f.mu.Lock()
	callback := f.callback
	f.mu.Unlock()
	if callback != nil {
		callback()
	}
}

func (f *softwareTestFrames) setUpdates(updates bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.updates = updates
}

type softwareFrameSink struct {
	frames chan *image.RGBA
}

func newSoftwareFrameSink() *softwareFrameSink {
	return &softwareFrameSink{frames: make(chan *image.RGBA, 8)}
}

func (s *softwareFrameSink) update(frame *image.RGBA) {
	s.frames <- frame
}

func waitSoftwareFrame(t *testing.T, sink *softwareFrameSink) *image.RGBA {
	t.Helper()

	select {
	case frame := <-sink.frames:
		return frame
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for a software frame")
	}

	return nil
}

func drainSoftwareFrames(sink *softwareFrameSink) {
	for {
		select {
		case <-sink.frames:
		default:
			return
		}
	}
}

func newSoftwareTestSurface(t *testing.T, renderer player.SoftwareRenderer, cfg SoftwareConfig) (Surface, *softwareFrameSink) {
	t.Helper()

	sink := newSoftwareFrameSink()
	cfg.Publish = func(fn func()) bool {
		fn()

		return true
	}
	cfg.Frame = sink.update
	surface, err := NewSoftware(renderer, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(surface.Close)

	return surface, sink
}

func TestNewSoftwareValidatesConfig(t *testing.T) {
	renderer := &softwareTestRenderer{render: &softwareTestFrames{}}

	for _, tc := range []struct {
		name     string
		renderer player.SoftwareRenderer
		cfg      SoftwareConfig
	}{
		{name: "nil renderer", renderer: nil, cfg: SoftwareConfig{Width: 8, Height: 6, Publish: func(func()) bool { return true }, Frame: func(*image.RGBA) {}}},
		{name: "no size", renderer: renderer, cfg: SoftwareConfig{Publish: func(func()) bool { return true }, Frame: func(*image.RGBA) {}}},
		{name: "no publisher", renderer: renderer, cfg: SoftwareConfig{Width: 8, Height: 6, Frame: func(*image.RGBA) {}}},
		{name: "no sink", renderer: renderer, cfg: SoftwareConfig{Width: 8, Height: 6, Publish: func(func()) bool { return true }}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewSoftware(tc.renderer, tc.cfg); !errors.Is(err, player.ErrInvalid) {
				t.Fatalf("NewSoftware() error = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestSoftwareSurfacePublishesAfterAttach(t *testing.T) {
	renderer := &softwareTestRenderer{render: &softwareTestFrames{}}
	renderer.render.setUpdates(true)
	surface, sink := newSoftwareTestSurface(t, renderer, SoftwareConfig{Width: 8, Height: 6})
	if _, ok := surface.(RenderSizer); !ok {
		t.Fatal("software surface does not implement RenderSizer")
	}

	renderer.render.signal()
	select {
	case frame := <-sink.frames:
		t.Fatalf("published %dx%d before Attach", frame.Rect.Dx(), frame.Rect.Dy())
	case <-time.After(100 * time.Millisecond):
	}

	if err := surface.Attach(0, Rect{}); err != nil {
		t.Fatal(err)
	}
	renderer.render.signal()
	frame := waitSoftwareFrame(t, sink)
	if frame.Rect.Dx() != 8 || frame.Rect.Dy() != 6 || frame.Stride != 32 {
		t.Fatalf("frame = %dx%d stride %d, want 8x6 stride 32", frame.Rect.Dx(), frame.Rect.Dy(), frame.Stride)
	}
	if frame.Pix[3] != 0xFF {
		t.Fatalf("alpha = %#x, want opaque", frame.Pix[3])
	}
}

func TestSoftwareSurfaceDetachStopsPublication(t *testing.T) {
	renderer := &softwareTestRenderer{render: &softwareTestFrames{}}
	renderer.render.setUpdates(true)
	surface, sink := newSoftwareTestSurface(t, renderer, SoftwareConfig{Width: 8, Height: 6})

	if err := surface.Attach(0, Rect{}); err != nil {
		t.Fatal(err)
	}
	renderer.render.signal()
	waitSoftwareFrame(t, sink)
	drainSoftwareFrames(sink)

	if err := surface.Detach(); err != nil {
		t.Fatal(err)
	}
	// A frame that already passed the visibility check may have completed
	// while Detach waited for it. Drop that frame before proving that a new
	// signal publishes nothing.
	drainSoftwareFrames(sink)
	renderer.render.signal()
	select {
	case frame := <-sink.frames:
		t.Fatalf("published %dx%d after Detach", frame.Rect.Dx(), frame.Rect.Dy())
	case <-time.After(100 * time.Millisecond):
	}
}

func TestSoftwareSurfaceSetRenderSizeCapsSource(t *testing.T) {
	renderer := &softwareTestRenderer{render: &softwareTestFrames{}}
	renderer.render.setUpdates(true)
	surface, _ := newSoftwareTestSurface(t, renderer, SoftwareConfig{
		Width:     1280,
		Height:    720,
		MaxWidth:  1920,
		MaxHeight: 1080,
	})

	sizer := surface.(RenderSizer)
	if err := sizer.SetRenderSize(3840, 2160); err != nil {
		t.Fatal(err)
	}
	if width, height := surface.Size(); width != 1920 || height != 1080 {
		t.Fatalf("size = %dx%d, want capped 1920x1080", width, height)
	}

	if err := sizer.SetRenderSize(640, 360); err != nil {
		t.Fatal(err)
	}
	if width, height := surface.Size(); width != 640 || height != 360 {
		t.Fatalf("size = %dx%d, want source size 640x360", width, height)
	}
}

func TestSoftwareSurfaceRejectsStaleGeneration(t *testing.T) {
	surface := &softwareSurface{
		stale: func(generation uint64) bool {
			return generation != 2
		},
	}
	if !surface.isStale(&sw.Frame{Generation: 1}) {
		t.Fatal("generation 1 frame was accepted after generation 2")
	}
	if surface.isStale(&sw.Frame{Generation: 2}) {
		t.Fatal("current generation frame was rejected")
	}
}

func TestSoftwareSurfaceForwardsRendererError(t *testing.T) {
	wantErr := errors.New("render failed")
	renderer := &softwareTestRenderer{render: &softwareTestFrames{err: wantErr}}
	renderer.render.setUpdates(true)
	surface, _ := newSoftwareTestSurface(t, renderer, SoftwareConfig{Width: 8, Height: 6})
	if err := surface.Attach(0, Rect{}); err != nil {
		t.Fatal(err)
	}

	renderer.render.signal()
	select {
	case err := <-surface.Errors():
		if !errors.Is(err, wantErr) {
			t.Fatalf("error = %v, want %v", err, wantErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for a renderer error")
	}
}

func TestCapRenderSize(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		width, height         int
		maxWidth, maxHeight   int
		wantWidth, wantHeight int
	}{
		{name: "within cap", width: 1280, height: 720, maxWidth: 1920, maxHeight: 1080, wantWidth: 1280, wantHeight: 720},
		{name: "4k source", width: 3840, height: 2160, maxWidth: 1920, maxHeight: 1080, wantWidth: 1920, wantHeight: 1080},
		{name: "portrait", width: 1080, height: 1920, maxWidth: 1920, maxHeight: 1080, wantWidth: 608, wantHeight: 1080},
		{name: "no cap", width: 3840, height: 2160, wantWidth: 3840, wantHeight: 2160},
		{name: "invalid", width: 0, height: 0, maxWidth: 1920, maxHeight: 1080},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gotWidth, gotHeight := capRenderSize(tc.width, tc.height, tc.maxWidth, tc.maxHeight)
			if gotWidth != tc.wantWidth || gotHeight != tc.wantHeight {
				t.Fatalf("capRenderSize = %dx%d, want %dx%d", gotWidth, gotHeight, tc.wantWidth, tc.wantHeight)
			}
		})
	}
}
