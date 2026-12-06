package sw

import (
	"errors"
	"sync"
	"testing"
	"time"

	"mumu/internal/player"
)

type fakeSoftwareRenderer struct {
	render *fakeFrameRenderer
	err    error
}

func (f *fakeSoftwareRenderer) NewSoftwareRenderContext() (player.SoftwareFrameRenderer, error) {
	if f.err != nil {
		return nil, f.err
	}

	return f.render, nil
}

type fakeFrameRenderer struct {
	mu       sync.Mutex
	updates  bool
	callback func()
	renders  int
	frees    int
	err      error
}

func newFakeRenderer() *fakeSoftwareRenderer {
	return &fakeSoftwareRenderer{render: &fakeFrameRenderer{}}
}

func (f *fakeFrameRenderer) SetUpdateCallback(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.callback = fn
}

func (f *fakeFrameRenderer) Update() bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.updates
}

func (f *fakeFrameRenderer) RenderRGBA(_, _, _ int, dst []byte) error {
	f.mu.Lock()
	err := f.err
	f.renders++
	f.mu.Unlock()

	if err != nil {
		return err
	}

	for i := 0; i < len(dst); i += 4 {
		dst[i], dst[i+1], dst[i+2], dst[i+3] = 0x20, 0x30, 0x40, 0xFF
	}

	return nil
}

func (f *fakeFrameRenderer) Free() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.frees++
}

func (f *fakeFrameRenderer) frameCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.renders
}

func (f *fakeFrameRenderer) freeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.frees
}

func (f *fakeFrameRenderer) setUpdates(updates bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.updates = updates
}

func (f *fakeFrameRenderer) signal() {
	f.mu.Lock()
	callback := f.callback
	f.mu.Unlock()
	if callback != nil {
		callback()
	}
}

func (f *fakeFrameRenderer) setError(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.err = err
}

func newTestPresenter(t *testing.T, renderer *fakeSoftwareRenderer, buffers int) *Presenter {
	t.Helper()
	presenter, err := New(renderer, Config{Width: 8, Height: 6, Buffers: buffers})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := presenter.Close(); err != nil {
			t.Errorf("close presenter: %v", err)
		}
	})

	return presenter
}

func TestPresenterPublishesAndReusesFrames(t *testing.T) {
	renderer := newFakeRenderer()
	renderer.render.setUpdates(true)
	presenter := newTestPresenter(t, renderer, 3)

	for i := range 3 {
		renderer.render.signal()
		frame := waitFrame(t, presenter)
		if frame.Width != 8 || frame.Height != 6 || frame.Stride != 32 {
			t.Fatalf("frame %d geometry = %dx%d stride %d", i, frame.Width, frame.Height, frame.Stride)
		}
		if len(frame.Pixels) != 4*8*6 {
			t.Fatalf("frame %d pixels = %d bytes", i, len(frame.Pixels))
		}
		frame.Release()
		frame.Release() // idempotent: a double release must not return the buffer twice
	}

	if got := renderer.render.frameCount(); got < 3 {
		t.Fatalf("renders = %d, want at least 3", got)
	}
	if got := presenter.Metrics().Published; got < 3 {
		t.Fatalf("published = %d, want at least 3", got)
	}
}

func TestPresenterSkipsWhenUpdateReportsNoFrame(t *testing.T) {
	renderer := newFakeRenderer()
	presenter := newTestPresenter(t, renderer, 3)

	renderer.render.signal()
	select {
	case frame := <-presenter.Frames():
		frame.Release()
		t.Fatal("frame published without an update")
	case <-time.After(100 * time.Millisecond):
	}

	if got := renderer.render.frameCount(); got != 0 {
		t.Fatalf("renders = %d, want 0", got)
	}
}

func TestPresenterStampsFrameGeneration(t *testing.T) {
	renderer := newFakeRenderer()
	renderer.render.setUpdates(true)
	presenter, err := New(renderer, Config{
		Width:      8,
		Height:     6,
		Generation: func() uint64 { return 7 },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := presenter.Close(); err != nil {
			t.Errorf("close presenter: %v", err)
		}
	})

	renderer.render.signal()
	frame := waitFrame(t, presenter)
	if frame.Generation != 7 {
		t.Fatalf("generation = %d, want 7", frame.Generation)
	}
	frame.Release()
}

func TestPresenterDropsWhenNoBufferIsFree(t *testing.T) {
	renderer := newFakeRenderer()
	renderer.render.setUpdates(true)
	presenter := newTestPresenter(t, renderer, 1)

	renderer.render.signal()
	frame := waitFrame(t, presenter)

	renderer.render.signal()
	deadline := time.Now().Add(2 * time.Second)
	for presenter.Metrics().DroppedNoFree == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := presenter.Metrics().DroppedNoFree; got == 0 {
		t.Fatal("no frame was dropped while the only buffer was held")
	}

	frame.Release()
	renderer.render.signal()
	next := waitFrame(t, presenter)
	next.Release()
}

func TestPresenterReportsRenderFailureAndClosesFrames(t *testing.T) {
	renderer := newFakeRenderer()
	renderer.render.setUpdates(true)
	presenter := newTestPresenter(t, renderer, 3)
	wantErr := errors.New("render failed")
	renderer.render.setError(wantErr)

	renderer.render.signal()

	select {
	case err := <-presenter.Errors():
		if !errors.Is(err, wantErr) {
			t.Fatalf("error = %v, want %v", err, wantErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("render failure was not reported")
	}
	select {
	case _, ok := <-presenter.Frames():
		if ok {
			t.Fatal("frames stayed open after a render failure")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("frames did not close after a render failure")
	}
	if got := presenter.Metrics().Failed; got != 1 {
		t.Fatalf("failed = %d, want 1", got)
	}
	if got := renderer.render.freeCount(); got != 1 {
		t.Fatalf("free calls = %d, want 1", got)
	}
}

func TestPresenterCloseIsIdempotentAndFreesOnce(t *testing.T) {
	renderer := newFakeRenderer()
	presenter := newTestPresenter(t, renderer, 3)

	if err := presenter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := presenter.Close(); err != nil {
		t.Fatal(err)
	}
	if got := renderer.render.freeCount(); got != 1 {
		t.Fatalf("free calls = %d, want 1", got)
	}
	if _, ok := <-presenter.Frames(); ok {
		t.Fatal("frames stayed open after close")
	}
}

func TestPresenterRejectsInvalidConfig(t *testing.T) {
	renderer := newFakeRenderer()
	for _, cfg := range []Config{{}, {Width: -1, Height: 2}, {Width: 2, Height: 0}} {
		if _, err := New(renderer, cfg); !errors.Is(err, player.ErrInvalid) {
			t.Fatalf("config %+v error = %v, want ErrInvalid", cfg, err)
		}
	}
	wantErr := errors.New("context failed")
	if _, err := New(&fakeSoftwareRenderer{err: wantErr}, Config{Width: 2, Height: 2}); !errors.Is(err, wantErr) {
		t.Fatalf("context error = %v, want %v", err, wantErr)
	}
}

func TestPresenterResizeKeepsOldFramesOutOfNewPool(t *testing.T) {
	renderer := newFakeRenderer()
	renderer.render.setUpdates(true)
	presenter := newTestPresenter(t, renderer, 3)

	renderer.render.signal()
	old := waitFrame(t, presenter)
	if old.Width != 8 || old.Height != 6 {
		t.Fatalf("old frame = %dx%d", old.Width, old.Height)
	}

	if err := presenter.Resize(10, 4); err != nil {
		t.Fatal(err)
	}
	old.Release()

	renderer.render.signal()
	next := waitFrame(t, presenter)
	if next.Width != 10 || next.Height != 4 || next.Stride != 40 {
		t.Fatalf("resized frame = %dx%d stride %d", next.Width, next.Height, next.Stride)
	}
	if len(next.Pixels) != 4*10*4 {
		t.Fatalf("resized pixels = %d bytes", len(next.Pixels))
	}
	next.Release()

	if err := presenter.Resize(0, 4); !errors.Is(err, player.ErrInvalid) {
		t.Fatalf("invalid resize error = %v, want ErrInvalid", err)
	}
}

func TestPercentile(t *testing.T) {
	samples := []time.Duration{
		5 * time.Millisecond, time.Millisecond, 3 * time.Millisecond, 2 * time.Millisecond, 4 * time.Millisecond,
	}
	if got := percentile(samples, 0.95); got != 5*time.Millisecond {
		t.Fatalf("p95 = %s, want 5ms", got)
	}
	if got := percentile(nil, 0.95); got != 0 {
		t.Fatalf("empty p95 = %s, want 0", got)
	}
}

func waitFrame(t *testing.T, presenter *Presenter) *Frame {
	t.Helper()
	select {
	case frame, ok := <-presenter.Frames():
		if !ok {
			t.Fatal("frames closed before a frame arrived")
		}

		return frame
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for a frame")
	}

	return nil
}
