package app

import (
	"errors"
	"strings"
	"testing"

	"mumu/internal/ui"
)

// A renderer failure closes the broken surface and asks for a retry instead of
// leaving a session that can only play audio.
func TestWatchSurfaceErrorsTearsDownPresentation(t *testing.T) {
	a, _ := newTestApp()
	surface := &fakeSurface{errors: make(chan error, 1)}
	a.surface = surface
	surface.errors <- errors.New("render failed")
	close(surface.errors)

	a.watchSurfaceErrors(surface)

	state := a.shell.Watch().State()
	if state.Kind != ui.WatchError {
		t.Fatalf("watch kind = %v, want error", state.Kind)
	}
	if !strings.Contains(state.Error, "renderer stopped") {
		t.Fatalf("error = %q, want a renderer message", state.Error)
	}
	if !surface.closed {
		t.Fatal("renderer failure left the surface open")
	}
	if a.surface != nil {
		t.Fatal("renderer failure left the surface installed")
	}
}
