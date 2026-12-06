package app

import (
	"context"
	"errors"
	"testing"

	"mumu/internal/player"
	"mumu/internal/video"
)

type softwareTestEngine struct {
	*fakeEngine
	err error
}

var _ player.SoftwareRenderer = (*softwareTestEngine)(nil)

func (e *softwareTestEngine) NewSoftwareRenderContext() (player.SoftwareFrameRenderer, error) {
	if e.err != nil {
		return nil, e.err
	}

	return &softwareTestFrames{}, nil
}

type softwareTestFrames struct{}

func (f *softwareTestFrames) SetUpdateCallback(func()) {}

func (f *softwareTestFrames) Update() bool { return false }

func (f *softwareTestFrames) RenderRGBA(int, int, int, []byte) error { return nil }

func (f *softwareTestFrames) Free() {}

func TestCreateSoftwareSurface(t *testing.T) {
	a, _ := newTestApp()
	engine := &softwareTestEngine{fakeEngine: newFakeEngine(t)}
	controller := player.New(engine)

	surface, bitmap, err := a.createSurface(video.ModeSoftware, engine, controller)
	if err != nil {
		t.Fatal(err)
	}
	if surface == nil {
		t.Fatal("software surface is nil")
	}
	if bitmap == nil {
		t.Fatal("software bitmap is nil")
	}
	surface.Close()
	if err := controller.Close(context.Background()); err != nil {
		t.Errorf("close controller: %v", err)
	}
}

func TestCreateSoftwareSurfaceReportsStartFailure(t *testing.T) {
	a, _ := newTestApp()
	wantErr := errors.New("render context unavailable")
	engine := &softwareTestEngine{fakeEngine: newFakeEngine(t), err: wantErr}
	controller := player.New(engine)

	surface, bitmap, err := a.createSurface(video.ModeSoftware, engine, controller)
	if surface != nil || bitmap != nil {
		t.Fatal("failed software surface returned resources")
	}
	if !errors.Is(err, video.ErrPresentation) {
		t.Fatalf("error = %v, want ErrPresentation", err)
	}
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want the render context error", err)
	}
	if err := controller.Close(context.Background()); err != nil {
		t.Errorf("close controller: %v", err)
	}
}

func TestCreateSurfaceUnsupportedMode(t *testing.T) {
	a, _ := newTestApp()

	surface, bitmap, err := a.createSurface(video.ModeUnsupported, nil, nil)
	if surface != nil || bitmap != nil || err != nil {
		t.Fatalf("unsupported mode = %v, %v, %v; want empty", surface, bitmap, err)
	}
}
