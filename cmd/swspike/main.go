//go:build (darwin && arm64) || ((windows || linux) && amd64)

// Command swspike runs the cross-platform libmpv software-rendering spike.
//
// It is an experiment, not a product build: one engine, one software render
// context and one MyGo bitmap exercise Watch/PiP presentation, overlays and
// frame handoff without a native video surface. It records CPU, RSS, frame
// cadence, drops and render timings for issue #55.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"log"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	myui "github.com/egoist/mygo/ui"
	mpv "github.com/gen2brain/go-mpv"

	"mumu/internal/player"
	"mumu/internal/player/libmpv"
	"mumu/internal/ui"
	"mumu/internal/video/sw"
)

type options struct {
	url          string
	duration     time.Duration
	transfers    int
	interval     time.Duration
	renderSize   string
	capture      string
	jsonPath     string
	allowPrivate bool
	muted        bool
	audioOutput  string
	debug        bool
	pauseAt      time.Duration
	resumeAt     time.Duration
	videoOutput  string
}

type spike struct {
	opts  options
	shell *ui.Shell

	win *mygo.Window
	pip *mygo.Window

	engine     *libmpv.Engine
	controller *player.Controller
	request    player.Request
	started    time.Time

	presenter    *sw.Presenter
	bitmap       *myui.Bitmap
	renderWidth  int
	renderHeight int

	mu        sync.Mutex
	snap      player.Snapshot
	pipActive bool
	closing   bool
	pending   *sw.Frame
	held      *sw.Frame
	pipOff    func()

	updateQueued  atomic.Bool
	presented     atomic.Uint64
	firstFrameAt  atomic.Int64
	firstFrame    chan struct{}
	firstOnce     sync.Once
	pumpDone      chan struct{}
	closeOnce     sync.Once
	finishOnce    sync.Once
	resizedSource bool

	transfers []transferEvidence
	sampler   systemSampler
	resultErr error

	publishMu      sync.Mutex
	publishSamples []time.Duration

	heartbeatMu      sync.Mutex
	heartbeatSamples []time.Duration
	heartbeatStop    chan struct{}
	heartbeatOnce    sync.Once
}

func main() {
	opts, err := parseOptions()
	if err != nil {
		log.Fatal(err)
	}
	if err := run(opts); err != nil {
		log.Fatal(err)
	}
}

func parseOptions() (options, error) {
	var opts options
	flag.StringVar(&opts.url, "url", "", "HLS URL of an authorized or synthetic fixture")
	flag.DurationVar(&opts.duration, "duration", 60*time.Second, "Run duration, at least 10s")
	flag.IntVar(&opts.transfers, "transfers", 0, "Automated Watch/PiP transfers to perform")
	flag.DurationVar(&opts.interval, "transfer-interval", 500*time.Millisecond, "Delay between automated transfers")
	flag.StringVar(&opts.renderSize, "render-size", "source", "Render size: source, or WIDTHxHEIGHT")
	flag.StringVar(&opts.capture, "capture", "", "PNG capture path of the active player window")
	flag.StringVar(&opts.jsonPath, "json", "", "Write run statistics to this JSON file")
	flag.BoolVar(&opts.allowPrivate, "allow-private", true, "Allow loopback/private fixture hosts")
	flag.BoolVar(&opts.muted, "muted", false, "Start muted")
	flag.StringVar(&opts.audioOutput, "audio-output", "", "libmpv audio output; empty uses the system default")
	flag.BoolVar(&opts.debug, "debug", false, "Log playback and render state at debug level")
	flag.DurationVar(&opts.pauseAt, "pause-at", 0, "Pause playback at this elapsed time, keeping the chrome visible")
	flag.DurationVar(&opts.resumeAt, "resume-at", 0, "Resume playback at this elapsed time, after --pause-at")
	flag.StringVar(&opts.videoOutput, "video-output", "libmpv", "libmpv for software rendering, null for the decode-only baseline")
	flag.Parse()

	if strings.TrimSpace(opts.url) == "" {
		return options{}, errors.New("--url is required")
	}
	if opts.duration < 10*time.Second {
		return options{}, errors.New("--duration must be at least 10s")
	}
	if opts.pauseAt < 0 || (opts.pauseAt > 0 && opts.pauseAt >= opts.duration) {
		return options{}, errors.New("--pause-at must be positive and shorter than --duration")
	}
	if opts.resumeAt < 0 || (opts.resumeAt > 0 && (opts.pauseAt == 0 || opts.resumeAt <= opts.pauseAt || opts.resumeAt >= opts.duration)) {
		return options{}, errors.New("--resume-at must be after --pause-at and shorter than --duration")
	}
	if opts.videoOutput != "libmpv" && opts.videoOutput != "null" {
		return options{}, errors.New("--video-output must be libmpv or null")
	}
	if opts.transfers < 0 {
		return options{}, errors.New("--transfers cannot be negative")
	}
	if opts.interval <= 0 {
		return options{}, errors.New("--transfer-interval must be positive")
	}

	return opts, nil
}

func run(opts options) error {
	level := slog.LevelInfo
	if opts.debug {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	if err := ui.RegisterFonts(); err != nil {
		slog.Warn("bundled fonts unavailable; using the system font", "error", err)
	}

	s := &spike{
		opts:          opts,
		shell:         ui.NewShell(),
		firstFrame:    make(chan struct{}),
		pumpDone:      make(chan struct{}),
		heartbeatStop: make(chan struct{}),
		started:       time.Now(),
	}
	s.shell.ShowWatch()

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { s.shutdown() })
	mygo.App.WhenReady(s.open)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		mygo.RunOnMain(mygo.App.Quit)
	}()

	if err := mygo.App.Run(); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return s.resultErr
}

func (s *spike) open() {
	s.win = mygo.NewWindow(mygo.WindowOptions{
		Title:           "mumu software-rendering spike",
		Width:           1280,
		Height:          720,
		UseContentSize:  true,
		MinWidth:        640,
		MinHeight:       360,
		BackgroundColor: ui.WindowBackground(),
		Content:         myui.View(s.shell.View),
	})
	s.configurePages()
	s.startHeartbeat()

	engine, err := libmpv.New(libmpv.Config{
		VideoOutput:       s.opts.videoOutput,
		HardwareDecoding:  "no",
		Volume:            player.DefaultVolume,
		Muted:             s.opts.muted,
		AudioOutput:       s.opts.audioOutput,
		BlockPrivateMedia: true,
		MetricsInterval:   500 * time.Millisecond,
		Logger:            slog.Default(),
	})
	if err != nil {
		s.fail(fmt.Errorf("open libmpv engine: %w", err))

		return
	}
	s.engine = engine

	s.controller = player.New(
		engine,
		player.WithInitialVolume(player.DefaultVolume),
		player.WithInitialMuted(s.opts.muted),
	)
	s.controller.Subscribe(s.publish)

	s.request = player.Request{
		Variants: []player.Variant{{
			Source: player.Source{
				URL:          s.opts.url,
				Scheme:       schemeOf(s.opts.url),
				AllowPrivate: s.opts.allowPrivate,
			},
			Quality: "auto",
		}},
		Quality: "auto",
	}

	if s.opts.videoOutput == "libmpv" {
		width, height, err := startingRenderSize(s.opts.renderSize)
		if err != nil {
			s.fail(err)

			return
		}
		if err := s.startPresentation(width, height); err != nil {
			s.fail(fmt.Errorf("start software renderer: %w", err))

			return
		}
	}

	if _, err := s.sampler.sample(); err != nil {
		slog.Warn("process sampler unavailable", "error", err)
	}
	if err := s.controller.PlayRequest(s.request); err != nil {
		s.fail(fmt.Errorf("start playback: %w", err))

		return
	}

	if s.opts.videoOutput == "libmpv" {
		go s.watchFirstFrame()
		go s.runTransfers()
	}
	if s.opts.pauseAt > 0 {
		time.AfterFunc(s.opts.pauseAt, func() {
			mygo.RunOnMain(func() { _ = s.controller.Pause() })
		})
	}
	if s.opts.resumeAt > 0 {
		time.AfterFunc(s.opts.resumeAt, func() {
			mygo.RunOnMain(func() { _ = s.controller.Resume() })
		})
	}
	time.AfterFunc(s.opts.duration, func() {
		mygo.RunOnMain(func() { s.finish("duration") })
	})
}

func (s *spike) configurePages() {
	watch := s.shell.Watch()
	watch.OnTogglePause = func() {
		snapshot := s.snapshot()
		if snapshot.State == player.StatePaused {
			_ = s.controller.Resume()

			return
		}
		_ = s.controller.Pause()
	}
	watch.OnToggleMute = func() { _ = s.controller.SetMuted(!s.snapshot().Muted) }
	watch.OnVolume = func(volume int) { _ = s.controller.SetVolume(volume) }
	watch.OnEnterPiP = func() { s.requestTransfer(true, 0) }
	watch.OnReturn = func() { s.requestTransfer(false, 0) }
	watch.OnRetry = func() { _ = s.controller.PlayRequest(s.request) }
	watch.OnFullscreen = func() { s.win.ToggleFullScreen() }
	watch.OnCancel = func() { _ = s.controller.Stop() }
	watch.OnFrame = func(ui.Rect) {}
	watch.OnBack = func() {}
	watch.OnSettings = func() {}
	watch.OnBrowse = func() {}
	watch.OnOpenControlCenter = func() {}
	watch.OnToggleFavorite = func() {}
	watch.OnSelectQuality = func(string) {}
	watch.OnSelectChannel = func(string) {}

	pip := s.shell.PiP()
	pip.OnReturn = func() { s.requestTransfer(false, 0) }
	pip.OnClose = func() { s.requestTransfer(false, 0) }
	pip.OnToggleMute = func() { _ = s.controller.SetMuted(!s.snapshot().Muted) }
	pip.OnTogglePause = func() {
		snapshot := s.snapshot()
		if snapshot.State == player.StatePaused {
			_ = s.controller.Resume()

			return
		}
		_ = s.controller.Pause()
	}
	pip.OnRetry = func() { _ = s.controller.PlayRequest(s.request) }
}

func (s *spike) snapshot() player.Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.snap
}

func (s *spike) publish(snapshot player.Snapshot) {
	slog.Debug(
		"spike snapshot",
		"state", snapshot.State,
		"detail", snapshot.Detail,
		"error", snapshot.Error,
		"width", snapshot.Metadata.Width,
		"height", snapshot.Metadata.Height,
		"vo", snapshot.Metadata.VideoOutput,
	)
	s.mu.Lock()
	s.snap = snapshot
	closing := s.closing
	s.mu.Unlock()
	if closing {
		return
	}

	s.ensureSourceSize(snapshot)
	s.win.Update(func() { s.applySnapshot() })
}

func (s *spike) applySnapshot() {
	snapshot := s.snapshot()
	s.mu.Lock()
	pipActive := s.pipActive
	s.mu.Unlock()

	s.shell.Watch().SetState(watchState(snapshot, pipActive))
	s.shell.PiP().SetState(pipState(snapshot))
	s.invalidatePiP()
}

func (s *spike) invalidatePiP() {
	s.mu.Lock()
	pip := s.pip
	s.mu.Unlock()
	if pip != nil {
		pip.Invalidate()
	}
}

// startPresentation creates the one render context before playback starts.
// vo=libmpv does not decode video until a render context exists, so waiting for
// the source dimensions first would deadlock the first video frame.
func (s *spike) startPresentation(width, height int) error {
	presenter, err := sw.New(s.engine, sw.Config{Width: width, Height: height})
	if err != nil {
		return err
	}

	bitmap := myui.NewBitmap(image.NewRGBA(image.Rect(0, 0, width, height)))
	s.shell.Watch().SetPicture(bitmap)
	s.shell.PiP().SetPicture(bitmap)

	s.mu.Lock()
	s.presenter = presenter
	s.bitmap = bitmap
	s.renderWidth, s.renderHeight = width, height
	s.mu.Unlock()

	go s.pump(presenter)
	go s.watchPresenterErrors(presenter)

	return nil
}

// ensureSourceSize switches the provisional 16:9 render size to the decoded
// source size once libmpv reports it. The render context and bitmap stay one.
func (s *spike) ensureSourceSize(snapshot player.Snapshot) {
	if strings.TrimSpace(strings.ToLower(s.opts.renderSize)) != "source" {
		return
	}
	if snapshot.Metadata.Width <= 0 || snapshot.Metadata.Height <= 0 {
		return
	}

	s.mu.Lock()
	if s.resizedSource || s.presenter == nil {
		s.mu.Unlock()

		return
	}
	s.resizedSource = true
	presenter := s.presenter
	s.renderWidth, s.renderHeight = snapshot.Metadata.Width, snapshot.Metadata.Height
	s.mu.Unlock()

	if err := presenter.Resize(snapshot.Metadata.Width, snapshot.Metadata.Height); err != nil {
		s.fail(fmt.Errorf("resize software renderer: %w", err))
	}
}

func (s *spike) pump(presenter *sw.Presenter) {
	defer close(s.pumpDone)

	for frame := range presenter.Frames() {
		s.mu.Lock()
		if s.pending != nil {
			s.pending.Release()
		}
		s.pending = frame
		s.mu.Unlock()
		s.postFrame()
	}
}

func (s *spike) postFrame() {
	if s.updateQueued.Swap(true) {
		return
	}

	win := s.win
	if win == nil {
		s.updateQueued.Store(false)

		return
	}

	win.Update(func() {
		s.updateQueued.Store(false)

		s.mu.Lock()
		frame := s.pending
		s.pending = nil
		previous := s.held
		s.held = nil
		bitmap := s.bitmap
		closing := s.closing
		s.mu.Unlock()

		if closing || frame == nil {
			if frame != nil {
				frame.Release()
			}
			if previous != nil {
				previous.Release()
			}

			return
		}

		started := time.Now()
		bitmap.Update(&image.RGBA{
			Pix:    frame.Pixels,
			Stride: frame.Stride,
			Rect:   image.Rect(0, 0, frame.Width, frame.Height),
		})
		s.recordPublish(time.Since(started))
		// The previous pixels are free once this Update replaced them; the
		// new frame stays held until the next Update for the same reason.
		if previous != nil {
			previous.Release()
		}
		s.mu.Lock()
		s.held = frame
		s.mu.Unlock()

		s.presented.Add(1)
		s.firstFrameAt.CompareAndSwap(0, time.Now().UnixNano())
		s.invalidatePiP()
		s.firstOnce.Do(func() { close(s.firstFrame) })
	})
}

func (s *spike) watchPresenterErrors(presenter *sw.Presenter) {
	err := <-presenter.Errors()
	if err != nil {
		s.fail(fmt.Errorf("software renderer: %w", err))
	}
}

// startHeartbeat measures how long the main thread takes to run a queued
// callback. It is the closest platform-independent proxy for UI stalls: a
// 100 ms sample is a visibly unresponsive window.
func (s *spike) startHeartbeat() {
	go func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-s.heartbeatStop:
				return
			case <-ticker.C:
			}
			if s.isClosing() {
				return
			}
			queued := time.Now()
			mygo.RunOnMain(func() {
				elapsed := time.Since(queued)
				s.heartbeatMu.Lock()
				const limit = 512
				if len(s.heartbeatSamples) == limit {
					copy(s.heartbeatSamples, s.heartbeatSamples[1:])
					s.heartbeatSamples = s.heartbeatSamples[:limit-1]
				}
				s.heartbeatSamples = append(s.heartbeatSamples, elapsed)
				s.heartbeatMu.Unlock()
			})
		}
	}()
}

func (s *spike) heartbeatMetrics() (p95, maxDuration time.Duration) {
	s.heartbeatMu.Lock()
	samples := append([]time.Duration(nil), s.heartbeatSamples...)
	s.heartbeatMu.Unlock()
	if len(samples) == 0 {
		return 0, 0
	}
	for _, sample := range samples {
		if sample > maxDuration {
			maxDuration = sample
		}
	}

	return durationPercentile(samples, 0.95), maxDuration
}

func (s *spike) recordPublish(elapsed time.Duration) {
	s.publishMu.Lock()
	defer s.publishMu.Unlock()

	const limit = 512
	if len(s.publishSamples) == limit {
		copy(s.publishSamples, s.publishSamples[1:])
		s.publishSamples = s.publishSamples[:limit-1]
	}
	s.publishSamples = append(s.publishSamples, elapsed)
}

func (s *spike) publishMetrics() (avg, p95, maxDuration time.Duration) {
	s.publishMu.Lock()
	samples := append([]time.Duration(nil), s.publishSamples...)
	s.publishMu.Unlock()
	if len(samples) == 0 {
		return 0, 0, 0
	}

	var total time.Duration
	for _, sample := range samples {
		total += sample
		if sample > maxDuration {
			maxDuration = sample
		}
	}

	return total / time.Duration(len(samples)), durationPercentile(samples, 0.95), maxDuration
}

func (s *spike) watchFirstFrame() {
	select {
	case <-s.firstFrame:
	case <-time.After(20 * time.Second):
		s.fail(errors.New("no software frame was presented within 20s"))
	}
}

func (s *spike) runTransfers() {
	if s.opts.transfers == 0 {
		return
	}

	select {
	case <-s.firstFrame:
	case <-time.After(20 * time.Second):
		return
	}

	for index := 1; index <= s.opts.transfers; index++ {
		time.Sleep(s.opts.interval)
		if s.isClosing() {
			return
		}
		toPiP := index%2 == 1
		mygo.RunOnMain(func() { s.transfer(toPiP, index) })
	}
}

func (s *spike) requestTransfer(toPiP bool, index int) {
	win := s.win
	if win == nil {
		return
	}
	win.Update(func() { s.transfer(toPiP, index) })
}

func (s *spike) transfer(toPiP bool, index int) {
	if s.isClosing() {
		return
	}

	s.mu.Lock()
	snapshot := s.snap
	already := s.pipActive == toPiP
	s.mu.Unlock()
	if already && index != 0 {
		return
	}

	if toPiP {
		if s.pip == nil {
			s.openPiP()
		}
		s.mu.Lock()
		s.pipActive = true
		s.mu.Unlock()
		s.applySnapshot()
		s.pip.Show()
		s.pip.Focus()
	} else {
		s.mu.Lock()
		s.pipActive = false
		s.mu.Unlock()
		if s.pip != nil {
			s.pip.Hide()
		}
		s.applySnapshot()
		s.win.Show()
		s.win.Focus()
	}

	s.mu.Lock()
	s.transfers = append(s.transfers, transferEvidence{
		Index:      index,
		Target:     targetName(toPiP),
		Timestamp:  time.Since(s.started).Seconds(),
		Playing:    snapshot.State == player.StatePlaying,
		Generation: snapshot.Generation,
		Episode:    snapshot.Episode,
	})
	s.mu.Unlock()
}

func (s *spike) openPiP() {
	pip := mygo.NewWindow(mygo.WindowOptions{
		Title:           "mumu software-rendering spike · PiP",
		Width:           640,
		Height:          360,
		UseContentSize:  true,
		MinWidth:        280,
		MinHeight:       158,
		Frameless:       true,
		CornerRadius:    14,
		Panel:           true,
		AlwaysOnTop:     true,
		BackgroundColor: "#09090B",
		Content:         myui.View(s.shell.PiPView),
	})
	off := pip.OnClose(func(e *mygo.CloseEvent) {
		e.PreventDefault()
		s.requestTransfer(false, 0)
	})
	s.mu.Lock()
	s.pip = pip
	s.pipOff = off
	s.mu.Unlock()
}

func (s *spike) isClosing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.closing
}

func (s *spike) fail(err error) {
	slog.Error("software-rendering spike failed", "error", err)
	s.mu.Lock()
	if s.resultErr == nil {
		s.resultErr = err
	}
	s.mu.Unlock()
	if s.win != nil {
		s.win.Update(func() {
			s.shell.Watch().SetState(ui.WatchState{
				Kind:    ui.WatchError,
				Channel: "Software rendering spike",
				Error:   err.Error(),
			})
		})
	}
	time.AfterFunc(2*time.Second, func() {
		mygo.RunOnMain(func() { s.finish("failure") })
	})
}

func (s *spike) finish(reason string) {
	s.finishOnce.Do(func() {
		// One last frame lets a state change reach the floating window's glyph
		// atlas before capture; a panel that paused six seconds ago may not
		// have drawn since then.
		s.win.Invalidate()
		s.invalidatePiP()
		time.AfterFunc(250*time.Millisecond, func() {
			mygo.RunOnMain(func() {
				result := s.collect(reason)
				if s.opts.jsonPath != "" {
					if err := writeStats(s.opts.jsonPath, result); err != nil {
						slog.Error("write statistics", "error", err)
					}
				}
				slog.Info(
					"software-rendering spike finished",
					"reason", reason,
					"frames_presented", result.Frames.Presented,
					"frames_dropped", result.Frames.DroppedNoFree,
					"cpu_percent_one_core", fmt.Sprintf("%.1f", result.Resources.CPUPercent),
					"max_rss_mib", fmt.Sprintf("%.1f", float64(result.Resources.MaxRSSBytes)/(1024*1024)),
					"transfers", result.Transfers,
				)
				mygo.App.Quit()
			})
		})
	})
}

func (s *spike) collect(reason string) stats {
	sample, sampleErr := s.sampler.sample()

	s.mu.Lock()
	presenter := s.presenter
	renderWidth, renderHeight := s.renderWidth, s.renderHeight
	transfers := append([]transferEvidence(nil), s.transfers...)
	s.mu.Unlock()

	snapshot := s.snapshot()
	result := stats{
		Schema:          1,
		OS:              runtime.GOOS,
		Arch:            runtime.GOARCH,
		GoVersion:       runtime.Version(),
		MyGoVersion:     moduleVersion("github.com/egoist/mygo"),
		VideoOutput:     s.opts.videoOutput,
		AudioOutput:     snapshot.Metadata.AudioOutput,
		VideoCodec:      snapshot.Metadata.VideoCodec,
		AudioCodec:      snapshot.Metadata.AudioCodec,
		HardwareDecoder: snapshot.Metadata.HardwareDecoder,
		Muted:           snapshot.Muted,
		SessionType:     sessionType(),
		GDKBackend:      envOr("GDK_BACKEND", "auto"),
		GPU:             envOr("MUMU_SPIKE_GPU", "unknown"),
		Fixture:         redactURL(s.opts.url),
		RenderSize:      s.opts.renderSize,
		RenderWidth:     renderWidth,
		RenderHeight:    renderHeight,
		DurationSeconds: time.Since(s.started).Seconds(),
		Transfers:       len(transfers),
		TransfersLog:    transfers,
		Notes:           []string{"reason: " + reason},
	}
	if name, version := mpv.RuntimeInfo(); version != 0 {
		result.MPVLibrary = name
		result.MPVClientAPI = fmt.Sprintf("%d.%d", version>>16, version&0xffff)
	}
	if changed := transferGenerationChanged(transfers); changed {
		result.Notes = append(result.Notes, "stream generation changed during transfers")
		s.mu.Lock()
		s.resultErr = errors.New("stream generation changed during transfers")
		s.mu.Unlock()
	}
	if len(transfers) > 0 {
		result.Notes = append(result.Notes, fmt.Sprintf("%d automated transfers for one presenter and one render context", len(transfers)))
	}

	if sampleErr != nil {
		result.Resources.SampleError = sampleErr.Error()
	} else {
		result.Resources.CPUPercent = sample.CPUPercent
		result.Resources.MaxRSSBytes = sample.MaxRSSBytes
	}

	heartbeatP95, heartbeatMax := s.heartbeatMetrics()
	result.UI.HeartbeatP95MS = milliseconds(heartbeatP95)
	result.UI.HeartbeatMaxMS = milliseconds(heartbeatMax)

	if presenter != nil {
		metrics := presenter.Metrics()
		result.Frames = frameStats{
			Rendered:         metrics.Rendered,
			Published:        metrics.Published,
			Presented:        s.presented.Load(),
			DroppedNoFree:    metrics.DroppedNoFree,
			DroppedCoalesced: coalescedDrops(metrics),
			SkippedNoFrame:   metrics.SkippedNoFrame,
			Wakes:            metrics.Wakes,
			Failed:           metrics.Failed,
			RenderAvgMS:      milliseconds(metrics.RenderAverage),
			RenderP95MS:      milliseconds(metrics.RenderP95),
			RenderMaxMS:      milliseconds(metrics.RenderMax),
		}
		avg, p95, maxPublish := s.publishMetrics()
		result.Frames.PublishAvgMS = milliseconds(avg)
		result.Frames.PublishP95MS = milliseconds(p95)
		result.Frames.PublishMaxMS = milliseconds(maxPublish)
		if metrics.Failed > 0 {
			s.mu.Lock()
			s.resultErr = errors.New("software renderer failed")
			s.mu.Unlock()
		}
		if first := s.firstFrameAt.Load(); first > 0 {
			presented := time.Since(time.Unix(0, first)).Seconds()
			result.FirstFrameSeconds = time.Unix(0, first).Sub(s.started).Seconds()
			result.PresentedSeconds = presented
			if presented > 0 {
				result.CadenceFPS = float64(result.Frames.Presented) / presented
			}
		}
	} else {
		result.Frames.Presented = s.presented.Load()
		if s.opts.videoOutput == "null" {
			result.Notes = append(result.Notes, "decode-only baseline: vo=null, no software presenter")
		} else {
			result.Notes = append(result.Notes, "software presenter never started")
		}
	}
	result.MediaSeconds = snapshot.Metrics.TimePos.Seconds()
	elapsed := result.PresentedSeconds
	if elapsed <= 0 {
		elapsed = result.DurationSeconds
	}
	if elapsed > 0 {
		result.RealtimeFactor = result.MediaSeconds / elapsed
	}

	if s.opts.capture != "" {
		path, err := s.captureWindow(s.win, s.opts.capture)
		if err != nil {
			result.Notes = append(result.Notes, "main capture failed: "+err.Error())
		} else {
			result.Capture = path
			result.Captures = append(result.Captures, path)
		}
		if s.pip != nil {
			pipPath := pipCapturePath(s.opts.capture)
			if path, err := s.captureWindow(s.pip, pipPath); err != nil {
				result.Notes = append(result.Notes, "pip capture failed: "+err.Error())
			} else {
				result.Captures = append(result.Captures, path)
			}
		}
	}

	return result
}

func (s *spike) captureWindow(window *mygo.Window, path string) (string, error) {
	if window == nil {
		return "", errors.New("no player window")
	}

	png, err := window.CapturePage()
	if err != nil {
		return "", err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, png, 0o644); err != nil {
		return "", err
	}

	return path, nil
}

func pipCapturePath(path string) string {
	extension := filepath.Ext(path)
	if extension == "" {
		return path + "-pip"
	}

	return strings.TrimSuffix(path, extension) + "-pip" + extension
}

func (s *spike) shutdown() {
	s.closeOnce.Do(func() {
		s.heartbeatOnce.Do(func() { close(s.heartbeatStop) })
		s.mu.Lock()
		s.closing = true
		presenter := s.presenter
		pending := s.pending
		held := s.held
		s.pending, s.held = nil, nil
		pip := s.pip
		off := s.pipOff
		controller := s.controller
		s.mu.Unlock()

		if presenter != nil {
			if err := presenter.Close(); err != nil {
				slog.Debug("close software presenter", "error", err)
			}
			<-s.pumpDone
			s.mu.Lock()
			pending = firstFrame(pending, s.pending)
			held = firstFrame(held, s.held)
			s.pending, s.held = nil, nil
			s.mu.Unlock()
		}
		if pending != nil {
			pending.Release()
		}
		if held != nil {
			held.Release()
		}

		if off != nil {
			off()
		}
		if pip != nil {
			pip.Close()
		}

		if controller != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := controller.Close(ctx); err != nil {
				slog.Debug("close controller", "error", err)
			}
		}
	})
}

func firstFrame(current, later *sw.Frame) *sw.Frame {
	if current != nil {
		return current
	}

	return later
}

func coalescedDrops(metrics sw.Metrics) uint64 {
	handled := metrics.Rendered + metrics.DroppedNoFree + metrics.SkippedNoFrame
	if metrics.Wakes <= handled {
		return 0
	}

	return metrics.Wakes - handled
}

func transferGenerationChanged(transfers []transferEvidence) bool {
	if len(transfers) < 2 {
		return false
	}
	first := transfers[0]
	for _, transfer := range transfers[1:] {
		if transfer.Generation != first.Generation || transfer.Episode != first.Episode {
			return true
		}
	}

	return false
}

func watchState(snapshot player.Snapshot, pipActive bool) ui.WatchState {
	return ui.WatchState{
		Kind:      watchKind(snapshot.State),
		Channel:   "Synthetic fixture",
		Source:    "software-rendering spike",
		Status:    snapshot.Detail,
		Error:     snapshot.Error,
		Live:      true,
		Volume:    snapshot.Volume,
		Muted:     snapshot.Muted,
		PiPActive: pipActive,
		Paused:    snapshot.State == player.StatePaused,
		Quality: ui.WatchQuality{
			Selected: snapshot.Quality.Selected,
			Current:  snapshot.Quality.Current,
			Known:    snapshot.Quality.Known,
			Fallback: snapshot.Quality.Fallback,
		},
		Recovery: ui.WatchRecovery{
			Attempt:     snapshot.Recovery.Attempt,
			MaxAttempts: snapshot.Recovery.MaxAttempts,
			Pending:     snapshot.Recovery.Pending,
			Terminal:    snapshot.Recovery.Terminal,
			RetryIn:     snapshot.Recovery.RetryIn,
		},
	}
}

func pipState(snapshot player.Snapshot) ui.PiPState {
	return ui.PiPState{
		Channel: "Synthetic fixture",
		Status:  snapshot.Detail,
		Error:   snapshot.Error,
		Muted:   snapshot.Muted,
		Paused:  snapshot.State == player.StatePaused,
		Live:    true,
		Quality: ui.WatchQuality{
			Selected: snapshot.Quality.Selected,
			Current:  snapshot.Quality.Current,
			Known:    snapshot.Quality.Known,
			Fallback: snapshot.Quality.Fallback,
		},
		Recovery: ui.WatchRecovery{
			Attempt:     snapshot.Recovery.Attempt,
			MaxAttempts: snapshot.Recovery.MaxAttempts,
			Pending:     snapshot.Recovery.Pending,
			Terminal:    snapshot.Recovery.Terminal,
			RetryIn:     snapshot.Recovery.RetryIn,
		},
	}
}

func watchKind(state player.State) ui.WatchKind {
	switch state {
	case player.StatePlaying:
		return ui.WatchPlaying
	case player.StateBuffering:
		return ui.WatchBuffering
	case player.StatePaused:
		return ui.WatchPaused
	case player.StateError:
		return ui.WatchError
	case player.StateStopping, player.StateStopped:
		return ui.WatchStopped
	default:
		return ui.WatchLoading
	}
}

func redactURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "<redacted>"
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""

	return parsed.String()
}

func schemeOf(url string) string {
	switch {
	case strings.HasPrefix(strings.ToLower(url), "https://"):
		return "https"
	case strings.HasPrefix(strings.ToLower(url), "http://"):
		return "http"
	default:
		return ""
	}
}

func targetName(toPiP bool) string {
	if toPiP {
		return "pip"
	}

	return "main"
}

// startingRenderSize is the size the render context must exist at before
// libmpv can report the decoded source size. Source mode starts at a 16:9
// provisional size and is resized by ensureSourceSize.
func startingRenderSize(value string) (int, int, error) {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" || value == "source" {
		return 1280, 720, nil
	}

	parts := strings.Split(value, "x")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid --render-size %q; use source or WIDTHxHEIGHT", value)
	}
	width, err := strconv.Atoi(parts[0])
	if err != nil || width <= 0 {
		return 0, 0, fmt.Errorf("invalid --render-size width %q", parts[0])
	}
	height, err := strconv.Atoi(parts[1])
	if err != nil || height <= 0 {
		return 0, 0, fmt.Errorf("invalid --render-size height %q", parts[1])
	}
	if width > 3840 || height > 2160 {
		return 0, 0, fmt.Errorf("--render-size %dx%d exceeds 3840x2160", width, height)
	}

	return width, height, nil
}

func writeStats(path string, result stats) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	return os.WriteFile(path, data, 0o644)
}

func sessionType() string {
	switch runtime.GOOS {
	case "darwin":
		return "cocoa"
	case "windows":
		return "win32"
	case "linux":
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			return "wayland"
		}
		if value := os.Getenv("XDG_SESSION_TYPE"); value != "" {
			return value
		}

		return "x11"
	default:
		return runtime.GOOS
	}
}
