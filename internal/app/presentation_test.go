package app

import (
	"errors"
	"fmt"
	"testing"

	"mumu/internal/player"
	"mumu/internal/ui"
	"mumu/internal/video"
)

// TestPlayReportsPresentationStartFailure covers a platform that selected a
// presentation path but could not start it. The session must fail instead of
// falling back to audio-only playback.
func TestPlayReportsPresentationStartFailure(t *testing.T) {
	a, _ := discoverTestApp(t)
	a.newEngine = func(string, int) (player.Engine, error) {
		return nil, fmt.Errorf("%w: %w", video.ErrPresentation, errors.New("no render context"))
	}

	a.playChannel(playbackTestChannel(), "My list")

	state := a.shell.Watch().State()
	if state.Kind != ui.WatchError || state.Error != presentationStartMessage {
		t.Fatalf("watch state=%+v", state)
	}
	if a.engine != nil || a.controller != nil {
		t.Fatal("failed presentation created playback")
	}
}

// TestPlayReportsUnsupportedPresentation covers the platform-independent app
// path: an engine factory that reports no video surface must produce the
// presentation error, without a controller or engine.
func TestPlayReportsUnsupportedPresentation(t *testing.T) {
	a, _ := discoverTestApp(t)
	a.newEngine = func(string, int) (player.Engine, error) { return nil, video.ErrUnsupported }

	a.playChannel(playbackTestChannel(), "My list")

	state := a.shell.Watch().State()
	if state.Kind != ui.WatchError || state.Error != presentationUnavailableMessage {
		t.Fatalf("watch state=%+v", state)
	}
	if a.engine != nil || a.controller != nil {
		t.Fatal("unsupported presentation created playback")
	}
}
