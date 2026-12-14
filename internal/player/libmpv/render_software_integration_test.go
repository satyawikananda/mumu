//go:build (darwin && arm64) || ((windows || linux) && amd64)

package libmpv_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"mumu/internal/player"
	"mumu/internal/player/libmpv"
)

// TestIntegrationSoftwareRender proves the real pinned libmpv runtime creates a
// software render context, decodes the fixture and returns opaque RGBA pixels.
// It uses no window and no UI, so it runs on every native runner.
func TestIntegrationSoftwareRender(t *testing.T) {
	requireIntegration(t, integrationGate)

	engine, err := libmpv.New(libmpv.Config{
		VideoOutput: "libmpv", AudioOutput: "null", HardwareDecoding: "no",
		Muted: true, BlockPrivateMedia: true, MetricsInterval: 100 * time.Millisecond,
		Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := engine.Close(closeCtx); err != nil {
			t.Errorf("close engine: %v", err)
		}
	})

	var renderer player.SoftwareRenderer = engine
	render, err := renderer.NewSoftwareRenderContext()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(render.Free)

	if _, err := renderer.NewSoftwareRenderContext(); !errors.Is(err, player.ErrRenderActive) {
		t.Fatalf("second context error = %v, want ErrRenderActive", err)
	}

	updates := make(chan struct{}, 1)
	render.SetUpdateCallback(func() {
		select {
		case updates <- struct{}{}:
		default:
		}
	})

	server := newSyntheticServer(t, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := engine.Load(ctx, 1, player.Source{
		URL: server.URL + "/live.m3u8", Scheme: "http", AllowPrivate: true,
	}); err != nil {
		t.Fatal(err)
	}

	metadata := waitEngineEvent(t, engine, func(event player.Event) bool {
		return event.Kind == player.EventMetrics && event.Metadata.Width > 0
	}).Metadata
	width, height := metadata.Width, metadata.Height
	buf := make([]byte, 4*width*height)
	rendered := 0
	deadline := time.Now().Add(15 * time.Second)
	for rendered < 3 && time.Now().Before(deadline) {
		select {
		case <-updates:
		case <-time.After(500 * time.Millisecond):
		}
		if !render.Update() && rendered > 0 {
			continue
		}
		if err := render.RenderRGBA(width, height, 4*width, buf); err != nil {
			t.Fatal(err)
		}
		rendered++
	}
	if rendered == 0 {
		t.Fatal("no software frame was rendered")
	}

	alpha := 0
	distinct := make(map[uint32]struct{}, 16)
	for i := 0; i < len(buf); i += 4 {
		if buf[i+3] != 0xFF {
			alpha++
		}
		if len(distinct) < 16 {
			distinct[uint32(buf[i])<<16|uint32(buf[i+1])<<8|uint32(buf[i+2])] = struct{}{}
		}
	}
	if alpha != 0 {
		t.Fatalf("%d pixels have non-opaque alpha", alpha)
	}
	if len(distinct) < 2 {
		t.Fatalf("frame is uniform: %d colors", len(distinct))
	}

	t.Logf("software render: %dx%d, %d frames, %d colors", width, height, rendered, len(distinct))

	if err := engine.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	render.Free()
	if err := engine.Close(ctx); err != nil {
		t.Fatal(err)
	}
}
