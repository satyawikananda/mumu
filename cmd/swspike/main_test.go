//go:build (darwin && arm64) || ((windows || linux) && amd64)

package main

import (
	"testing"

	"mumu/internal/video/sw"
)

func TestStartingRenderSize(t *testing.T) {
	tests := []struct {
		value       string
		width       int
		height      int
		wantInvalid bool
	}{
		{value: "", width: 1280, height: 720},
		{value: "source", width: 1280, height: 720},
		{value: "640x360", width: 640, height: 360},
		{value: "SOURCE", width: 1280, height: 720},
		{value: "0x360", wantInvalid: true},
		{value: "640x0", wantInvalid: true},
		{value: "640", wantInvalid: true},
		{value: "640x", wantInvalid: true},
		{value: "3840x2161", wantInvalid: true},
	}

	for _, test := range tests {
		t.Run(test.value, func(t *testing.T) {
			width, height, err := startingRenderSize(test.value)
			if test.wantInvalid {
				if err == nil {
					t.Fatalf("%q accepted", test.value)
				}

				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if width != test.width || height != test.height {
				t.Fatalf("size = %dx%d, want %dx%d", width, height, test.width, test.height)
			}
		})
	}
}

func TestRedactURL(t *testing.T) {
	tests := map[string]string{
		"http://127.0.0.1:18765/index.m3u8":               "http://127.0.0.1:18765/index.m3u8",
		"https://user:pass@example.com/live.m3u8?token=x": "https://example.com/live.m3u8",
		"not a url": "<redacted>",
	}
	for raw, want := range tests {
		if got := redactURL(raw); got != want {
			t.Fatalf("redactURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestPipCapturePath(t *testing.T) {
	tests := map[string]string{
		"build/frame.png":  "build/frame-pip.png",
		"build/frame":      "build/frame-pip",
		"build/frame.webp": "build/frame-pip.webp",
	}
	for path, want := range tests {
		if got := pipCapturePath(path); got != want {
			t.Fatalf("pipCapturePath(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestTransferGenerationChanged(t *testing.T) {
	if transferGenerationChanged(nil) {
		t.Fatal("no transfers reported a change")
	}
	same := []transferEvidence{{Generation: 1, Episode: 2}, {Generation: 1, Episode: 2}}
	if transferGenerationChanged(same) {
		t.Fatal("identical generations reported a change")
	}
	different := []transferEvidence{{Generation: 1, Episode: 2}, {Generation: 3, Episode: 2}}
	if !transferGenerationChanged(different) {
		t.Fatal("a generation change was missed")
	}
}

func TestCoalescedDrops(t *testing.T) {
	tests := []struct {
		name    string
		metrics sw.Metrics
		want    uint64
	}{
		{name: "none", metrics: sw.Metrics{Wakes: 10, Rendered: 10}},
		{name: "rendered and dropped", metrics: sw.Metrics{Wakes: 10, Rendered: 7, DroppedNoFree: 2, SkippedNoFrame: 1}},
		{name: "coalesced", metrics: sw.Metrics{Wakes: 10, Rendered: 6}, want: 4},
		{name: "more handled than wakes", metrics: sw.Metrics{Wakes: 2, Rendered: 3}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := coalescedDrops(test.metrics); got != test.want {
				t.Fatalf("coalescedDrops(%+v) = %d, want %d", test.metrics, got, test.want)
			}
		})
	}
}
