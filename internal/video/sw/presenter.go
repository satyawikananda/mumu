// Package sw turns a player software renderer into a bounded stream of RGBA
// frames for a UI toolkit.
//
// It owns no window and imports no UI package: a caller publishes each frame
// with its own main-thread mechanism, then releases it. The presenter reuses a
// small buffer pool and coalesces render wakeups, so a slow UI drops frames
// instead of growing an unbounded queue or blocking libmpv's decoder.
package sw

import (
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"mumu/internal/player"
)

const (
	// DefaultBuffers is the number of pixel buffers kept for one render size.
	// One frame is in the channel, one may be in the UI and one stays free for
	// the renderer.
	defaultBuffers = 3
	// updateSignal is the number of wakeups kept from mpv's update callback.
	// More are pointless: one render covers every frame that arrived while the
	// last one ran.
	updateSignal = 1
	// latencySamples bounds per-frame render durations kept for percentiles.
	latencySamples = 512
)

// Frame is one rendered RGBA picture. Pixels are premultiplied RGBA with
// opaque alpha, with Stride bytes per row.
//
// Generation is the playback generation that produced the frame. A caller can
// use it to reject frames from a channel load that has already been replaced.
//
// The frame owns one buffer until Release returns it to the presenter. A
// caller must Release every frame it receives, including when it skips a
// frame because a newer one arrived.
type Frame struct {
	Pixels        []byte
	Width, Height int
	Stride        int
	Generation    uint64
	release       func([]byte)
	releaseOnce   sync.Once
}

// Release returns the frame's buffer to the presenter. It is idempotent.
func (f *Frame) Release() {
	if f == nil {
		return
	}
	f.releaseOnce.Do(func() {
		if f.release != nil {
			f.release(f.Pixels)
		}
	})
}

// Config controls one software presenter. Width and Height are the initial
// render size in pixels; Resize changes it without a new render context.
//
// Generation, when set, stamps every rendered frame with the current playback
// generation. It is called from the render goroutine and must be safe for
// concurrent use.
type Config struct {
	Width      int
	Height     int
	Buffers    int
	Generation func() uint64
}

type size struct {
	width, height int
}

// Metrics is a snapshot of presenter counters and render timings.
type Metrics struct {
	Rendered       uint64
	Published      uint64
	DroppedNoFree  uint64
	SkippedNoFrame uint64
	Wakes          uint64
	Failed         uint64
	RenderAverage  time.Duration
	RenderP95      time.Duration
	RenderMax      time.Duration
}

// Presenter renders one engine's frames and publishes them.
//
// Frames is a one-slot channel: it always holds the newest rendered frame and
// the render loop waits while the slot is full. This bounds memory and latency;
// mpv keeps decoding, and update callbacks that arrive meanwhile collapse into
// the next wakeup.
type Presenter struct {
	render       player.SoftwareFrameRenderer
	cfg          Config
	generationFn func() uint64

	frames chan *Frame
	free   chan []byte
	wake   chan struct{}
	resize chan size
	stop   chan struct{}
	done   chan struct{}
	errs   chan error

	width, height int
	generation    atomic.Uint64

	stopOnce  sync.Once
	closeOnce sync.Once

	rendered       atomic.Uint64
	published      atomic.Uint64
	droppedNoFree  atomic.Uint64
	skippedNoFrame atomic.Uint64
	wakes          atomic.Uint64
	failed         atomic.Uint64

	latencyMu sync.Mutex
	latency   []time.Duration
}

// New creates the one software render context and starts its render loop. The
// caller must Close the presenter before closing the engine.
func New(renderer player.SoftwareRenderer, cfg Config) (*Presenter, error) {
	if renderer == nil {
		return nil, fmt.Errorf("%w: nil software renderer", player.ErrInvalid)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, fmt.Errorf("%w: software render size %dx%d", player.ErrInvalid, cfg.Width, cfg.Height)
	}
	if cfg.Buffers <= 0 {
		cfg.Buffers = defaultBuffers
	}
	render, err := renderer.NewSoftwareRenderContext()
	if err != nil {
		return nil, err
	}

	p := &Presenter{
		render:       render,
		cfg:          cfg,
		generationFn: cfg.Generation,
		frames:       make(chan *Frame, 1),
		free:         make(chan []byte, cfg.Buffers),
		wake:         make(chan struct{}, updateSignal),
		resize:       make(chan size, 1),
		stop:         make(chan struct{}),
		done:         make(chan struct{}),
		errs:         make(chan error, 1),
	}
	p.width, p.height = cfg.Width, cfg.Height
	for range cfg.Buffers {
		p.free <- make([]byte, 4*cfg.Width*cfg.Height)
	}

	p.render.SetUpdateCallback(p.signalCallback)
	go p.run()

	return p, nil
}

// Frames returns the stream of rendered frames. It closes when the presenter
// stops, including after a render failure.
func (p *Presenter) Frames() <-chan *Frame {
	return p.frames
}

// Errors reports the first render failure and closes when the presenter stops.
func (p *Presenter) Errors() <-chan error {
	return p.errs
}

// Metrics returns the current counters and render timings.
func (p *Presenter) Metrics() Metrics {
	p.latencyMu.Lock()
	samples := append([]time.Duration(nil), p.latency...)
	p.latencyMu.Unlock()

	metrics := Metrics{
		Rendered:       p.rendered.Load(),
		Published:      p.published.Load(),
		DroppedNoFree:  p.droppedNoFree.Load(),
		SkippedNoFrame: p.skippedNoFrame.Load(),
		Wakes:          p.wakes.Load(),
		Failed:         p.failed.Load(),
	}
	if len(samples) == 0 {
		return metrics
	}

	var total time.Duration
	for _, sample := range samples {
		total += sample
		if sample > metrics.RenderMax {
			metrics.RenderMax = sample
		}
	}
	metrics.RenderAverage = total / time.Duration(len(samples))
	metrics.RenderP95 = percentile(samples, 0.95)

	return metrics
}

// Resize changes the render size for later frames. Frames already handed to
// the caller keep their buffers and geometry; their release cannot return
// those buffers to the new pool. The render context and engine stay alive.
func (p *Presenter) Resize(width, height int) error {
	if width <= 0 || height <= 0 {
		return fmt.Errorf("%w: software render size %dx%d", player.ErrInvalid, width, height)
	}

	request := size{width: width, height: height}
	select {
	case <-p.resize:
	default:
	}
	select {
	case p.resize <- request:
	case <-p.stop:
		return nil
	}
	p.signal()

	return nil
}

// Close stops the render loop and frees the render context. It is idempotent
// and must run before the engine closes.
func (p *Presenter) Close() error {
	p.closeOnce.Do(func() {
		p.stopOnce.Do(func() { close(p.stop) })
		<-p.done
	})

	return nil
}

func (p *Presenter) signalCallback() {
	p.wakes.Add(1)
	p.signal()
}

// frameGeneration returns the playback generation stamped on a new frame.
func (p *Presenter) frameGeneration() uint64 {
	if p.generationFn == nil {
		return 0
	}

	return p.generationFn()
}

func (p *Presenter) signal() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *Presenter) run() {
	defer close(p.done)
	defer close(p.frames)
	defer close(p.errs)
	defer p.render.Free()

	p.signal()

	for {
		select {
		case <-p.stop:
			return
		case request := <-p.resize:
			p.applySize(request)
			continue
		case <-p.wake:
		}

		if !p.render.Update() {
			p.skippedNoFrame.Add(1)
			continue
		}

		buffer, ok := p.takeBuffer()
		if !ok {
			p.droppedNoFree.Add(1)
			continue
		}

		started := time.Now()
		frameGeneration := p.frameGeneration()
		err := p.render.RenderRGBA(p.width, p.height, 4*p.width, buffer)
		elapsed := time.Since(started)
		p.record(elapsed)
		if err != nil {
			p.failed.Add(1)
			p.report(err)

			return
		}
		p.rendered.Add(1)

		generation := p.generation.Load()
		free := p.free
		frame := &Frame{
			Pixels:     buffer,
			Width:      p.width,
			Height:     p.height,
			Stride:     4 * p.width,
			Generation: frameGeneration,
			release: func(pixels []byte) {
				if p.generation.Load() != generation {
					return
				}
				select {
				case free <- pixels:
				default:
				}
			},
		}
		select {
		case p.frames <- frame:
			p.published.Add(1)
		case <-p.stop:
			return
		}
	}
}

func (p *Presenter) applySize(request size) {
	if request.width == p.width && request.height == p.height {
		return
	}

	p.width, p.height = request.width, request.height
	p.generation.Add(1)
	p.free = make(chan []byte, p.cfg.Buffers)
	for range p.cfg.Buffers {
		p.free <- make([]byte, 4*p.width*p.height)
	}
}

func (p *Presenter) takeBuffer() ([]byte, bool) {
	select {
	case buffer := <-p.free:
		return buffer, true
	default:
		return nil, false
	}
}

func (p *Presenter) record(elapsed time.Duration) {
	p.latencyMu.Lock()
	defer p.latencyMu.Unlock()

	if len(p.latency) == latencySamples {
		copy(p.latency, p.latency[1:])
		p.latency = p.latency[:latencySamples-1]
	}
	p.latency = append(p.latency, elapsed)
}

func (p *Presenter) report(err error) {
	select {
	case p.errs <- err:
	default:
	}
}

// percentile returns the nearest-rank percentile of a non-empty sample set.
func percentile(samples []time.Duration, fraction float64) time.Duration {
	if len(samples) == 0 {
		return 0
	}

	index := int(float64(len(samples))*fraction+0.5) - 1
	index = max(0, min(index, len(samples)-1))

	ordered := append([]time.Duration(nil), samples...)
	slices.Sort(ordered)

	return ordered[index]
}
