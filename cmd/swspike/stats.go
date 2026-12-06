package main

import (
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"time"
)

// systemSample is one process resource reading. CPUPercent is the share of one
// logical core used since the previous sample, so a multi-threaded process can
// exceed 100. MaxRSSBytes is the peak resident set, which is the useful bound
// for a short benchmark.
type systemSample struct {
	CPUPercent  float64
	MaxRSSBytes uint64
}

// stats is the machine-readable evidence a spike run writes to --json.
type stats struct {
	Schema            int                `json:"schema"`
	OS                string             `json:"os"`
	Arch              string             `json:"arch"`
	GoVersion         string             `json:"go_version"`
	MyGoVersion       string             `json:"mygo_version"`
	MPVLibrary        string             `json:"mpv_library"`
	MPVClientAPI      string             `json:"mpv_client_api"`
	SessionType       string             `json:"session_type"`
	GDKBackend        string             `json:"gdk_backend,omitempty"`
	GPU               string             `json:"gpu"`
	Fixture           string             `json:"fixture"`
	RenderSize        string             `json:"render_size"`
	RenderWidth       int                `json:"render_width,omitempty"`
	RenderHeight      int                `json:"render_height,omitempty"`
	DurationSeconds   float64            `json:"duration_seconds"`
	FirstFrameSeconds float64            `json:"first_frame_seconds,omitempty"`
	PresentedSeconds  float64            `json:"presented_seconds,omitempty"`
	CadenceFPS        float64            `json:"cadence_fps,omitempty"`
	MediaSeconds      float64            `json:"media_seconds,omitempty"`
	RealtimeFactor    float64            `json:"realtime_factor,omitempty"`
	VideoOutput       string             `json:"video_output"`
	AudioOutput       string             `json:"audio_output"`
	VideoCodec        string             `json:"video_codec"`
	AudioCodec        string             `json:"audio_codec"`
	HardwareDecoder   string             `json:"hardware_decoder,omitempty"`
	Muted             bool               `json:"muted"`
	Transfers         int                `json:"transfers"`
	Frames            frameStats         `json:"frames"`
	Resources         resourceStats      `json:"resources"`
	UI                uiStats            `json:"ui"`
	Capture           string             `json:"capture,omitempty"`
	Captures          []string           `json:"captures,omitempty"`
	Notes             []string           `json:"notes,omitempty"`
	TransfersLog      []transferEvidence `json:"transfers_log,omitempty"`
}

type frameStats struct {
	Rendered         uint64  `json:"rendered"`
	Published        uint64  `json:"published"`
	Presented        uint64  `json:"presented"`
	DroppedNoFree    uint64  `json:"dropped_no_free"`
	DroppedCoalesced uint64  `json:"dropped_coalesced_estimate"`
	SkippedNoFrame   uint64  `json:"skipped_no_frame"`
	Wakes            uint64  `json:"wakes"`
	Failed           uint64  `json:"failed"`
	RenderAvgMS      float64 `json:"render_avg_ms"`
	RenderP95MS      float64 `json:"render_p95_ms"`
	RenderMaxMS      float64 `json:"render_max_ms"`
	PublishAvgMS     float64 `json:"publish_avg_ms"`
	PublishP95MS     float64 `json:"publish_p95_ms"`
	PublishMaxMS     float64 `json:"publish_max_ms"`
}

type uiStats struct {
	HeartbeatP95MS float64 `json:"heartbeat_p95_ms"`
	HeartbeatMaxMS float64 `json:"heartbeat_max_ms"`
}

type resourceStats struct {
	CPUPercent  float64 `json:"cpu_percent_one_core"`
	MaxRSSBytes uint64  `json:"max_rss_bytes"`
	SampleError string  `json:"sample_error,omitempty"`
}

type transferEvidence struct {
	Index      int     `json:"index"`
	Target     string  `json:"target"`
	Timestamp  float64 `json:"timestamp_seconds"`
	Playing    bool    `json:"playing"`
	Generation uint64  `json:"generation"`
	Episode    uint64  `json:"episode"`
}

func moduleVersion(path string) string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	if info.Main.Path == path {
		return info.Main.Version
	}
	for _, dependency := range info.Deps {
		if dependency.Path == path {
			if dependency.Replace != nil {
				return dependency.Replace.Version
			}

			return dependency.Version
		}
	}

	return "unknown"
}

func milliseconds(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}

func durationPercentile(samples []time.Duration, fraction float64) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	index := int(float64(len(samples))*fraction+0.5) - 1
	index = max(0, min(index, len(samples)-1))
	ordered := append([]time.Duration(nil), samples...)
	slices.Sort(ordered)

	return ordered[index]
}

func envOr(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}

	return fallback
}
