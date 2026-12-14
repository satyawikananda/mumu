# ADR 0001: Cross-platform software video presentation

- **Status:** Conditional, promoted on windows/amd64; Linux remains flagged.
  macOS supplementary evidence recorded; Windows 11 and Ubuntu 24.04 target
  evidence is still pending. The production adapter is the default on
  windows/amd64 and stays behind the `mumu_swpresent` build tag on linux/amd64,
  so default Linux builds remain unsupported.
- **Issue:** [#55](https://github.com/satyawikananda/mumu/issues/55)
- **Baseline:** `75f082a` (main, 19 Nov 2026), rechecked at the issue-55 branch.
- **Scope:** spike evidence plus the production adapter for #56. Windows amd64
  presentation is promoted in code; the release gate still requires the native
  Windows GUI and performance runs. Linux remains flagged.

## Context

The production macOS player presents video through a retained `NSOpenGLView`
placed under MyGo's surface. That bridge is macOS-only, and MyGo has no portable
native video texture. Windows amd64 now presents through one software bitmap by
default. Default Linux builds still run the headless libmpv engine and refuse to
play because presenting audio without a picture is not watching.

The spike must answer whether libmpv's software render API is a viable portable
presentation path on Windows 11 and Ubuntu 24.04, before any production UI depends
on it. It must also measure the cost of publishing every frame through
`ui.Bitmap.Update` rather than a native surface.

## Decision under evaluation

Use one libmpv client and one `mpv_render_context` created with
`mpv_render_context_create` and the `sw` API type. Each rendered frame is
converted to premultiplied RGBA and published to one `ui.Bitmap` on the MyGo main
thread. Watch and PiP share the one session, one client and one render context.

The spike is isolated in `cmd/swspike`. The same `sw` presenter backs a
production adapter in `internal/video/software.go`. It compiles for
`windows/amd64` by default and for `linux/amd64` behind `mumu_swpresent`; other
Linux builds keep the unsupported message. Production Watch/PiP keep the
existing macOS native surface path; `Watch.SetPicture` and `PiP.SetPicture`
remain optional and accept no picture there.

## Implemented contract

### Renderer port

`internal/player/software.go` adds a separate port; it does not overload the
OpenGL `FrameRenderer`:

```go
type SoftwareRenderer interface {
    NewSoftwareRenderContext() (SoftwareFrameRenderer, error)
}

type SoftwareFrameRenderer interface {
    SetUpdateCallback(fn func())
    Update() bool
    RenderRGBA(width, height, stride int, dst []byte) error
    Free()
}
```

`internal/player/libmpv/render_software.go` implements the port on the existing
engine. It uses `NewRenderContextSW()` and `RenderSW(..., "rgb0", ...)`, then
fills the unused fourth byte with `0xFF` so MyGo reads premultiplied RGBA with
opaque alpha. It validates size, stride and buffer length before calling libmpv.

- One context per engine. A second creation fails with
  `player.ErrRenderActive`.
- `Free` is idempotent and must run before the engine closes.
- `vo=libmpv` must be configured before the client starts.
- The adapter is compiled for `darwin/arm64`, `windows/amd64` and `linux/amd64`;
  other targets keep the stub.

### Frame handoff

`internal/video/sw` owns the bounded frame pipeline:

- three reusable RGBA buffers;
- one-slot frame channel that holds the newest rendered frame;
- a bounded wake channel that coalesces mpv update callbacks;
- main-thread publication through the caller's `Window.Update`;
- frames stay held until the next `Bitmap.Update`, because MyGo documents that
  the previous pixels may be reused only then;
- resize changes the render size without a second render context; outstanding
  old frames cannot return their buffers to the new pool.

The presenter drops a frame rather than blocking the decoder when no buffer is
free. `Metrics` and the spike JSON record rendered, published, presented,
dropped, coalesced wakeups, skipped updates and render timings.

### Lifetime

The order is fixed:

```text
presenter.Close()      stop render loop, free render context
controller.Close()     stop the engine and destroy the client
```

The one bitmap and the one render context are not recreated by Watch/PiP
transfers. A transfer only changes which window shows the bitmap; it does not
call `Play` or `loadfile`.

### UI seam

`Watch.SetPicture` and `PiP.SetPicture` draw the bitmap with
`ui.Image(...).Fill().Fit(ui.Contain).IgnoreInput(true)` below the chrome.
Without a picture, both pages behave exactly as before. The native surface path
on macOS is unchanged.

### Flagged production adapter

`internal/video/software.go` implements the same `Surface` port for the bitmap
path. It adds:

- one bounded main-thread frame handoff built on the spike presenter;
- visibility through `Attach`/`Detach`, without a native window handle;
- a framed source-size follow with a `1920x1080` cap and no upscale;
- playback-generation stamping so a channel switch drops old frames;
- renderer-failure teardown before Retry builds a new session.

`internal/app` creates one bitmap shared by Watch and PiP and sets both pictures
on the UI thread. `hwdec=no` matches the validated software decode path.
Windows/amd64 enables it by default; linux/amd64 still requires the
`mumu_swpresent` build tag. This implementation is not target evidence.

## Evidence

### Supplementary macOS run

This host is a MacBook Air M3, 8 GB, macOS 27.0.1, MyGo 0.9.0, Go 1.27.3, pinned
LGPL libmpv 0.42.0 / FFmpeg 9.0.2 (client API 2.6). It is **not** one of the
target platforms; these numbers only de-risk the implementation.

Fixture: `tools/hlsfixture` synthetic H.264/AAC test pattern. Each run is 20 s,
muted, `--render-size source`, one fixture at a time. `cadence_fps` is frames
presented divided by the time from the first presented frame to the end.
`cpu_percent_one_core` is process CPU sampled by `getrusage`; `max_rss_bytes` is
peak RSS.

| Case | Cadence | CPU (one core) | Peak RSS | Render avg / p95 | Drops (no-free / coalesced) |
|---|---:|---:|---:|---:|---:|
| 720p60 | 60.0 fps | 81.3% | 209.7 MB | 16.65 / 20.49 ms | 0 / 2 |
| 1080p30 | 29.1 fps | 88.1% | 235.4 MB | 33.30 / 47.99 ms | 0 / 2 |
| 1080p60 | 40.1 fps | 118.5% | 264.0 MB | 25.44 / 39.58 ms | 0 / 2 |
| 1080p60, render 1280x720 | 38.3 fps | 102.6% | 217.7 MB | 24.18 / 37.81 ms | 1 / 3 |
| 1080p30, 10 min soak | 28.1 fps | 86.7% | 222.0 MB | 33.57 / 38.96 ms | 9 / 35 |

Observations:

- The 20 s 720p60 and 1080p30 runs reach their source cadence within 5% and stay
  under the provisional CPU and RSS thresholds.
- The 10-minute 1080p30 soak averaged 28.1 fps, 6.3% below the 30 fps source.
  It therefore misses the provisional ±5% cadence rule even though its drop,
  CPU, RSS and heartbeat results pass. Treat 1080p30 as borderline until a
  target run shows whether the long-run dip is thermal, scheduling or fixture
  related.
- 1080p60 does not reach 60 fps. Rendering the 1080p60 source at 1280x720 did not
  recover the cadence (38.3 fps), so the limit is the software decode/render
  pipeline, not the final upload size. A production path cannot claim 1080p60 on
  comparable hardware.
- The 10-minute 1080p30 soak completed with 16,846 presented frames, 9 no-free
  drops (0.05%), media time 597.2 s over 600 s wall, and main-thread heartbeat
  p95 0.09 ms / max 1.7 ms. Its 20 transfers spanned 22 s to 403 s with one
  generation and one episode.
- A separate 20-transfer run (720p30 fixture) completed 20 transfers with one
  episode and one generation, one presenter and one render context. One frame
  was dropped while a transfer was opening a window; there was no stream reload.
- Pause holds the last bitmap frame and stops audio. Resume follows the
  controller's existing live-edge behaviour.
- `Window.CapturePage` of the floating panel produced font-glyph placeholders in
  two captures even though a real macOS screen capture showed the correct PiP
  chrome. The capture path is therefore not sufficient evidence for PiP text;
  use an OS screenshot for that check.

### Target runs

These rows are intentionally blank until the maintainer runs the commands on the
provided machines. A blank row is not a pass.

| Target | Session | Cadence 720p60 / 1080p30 | CPU / RSS | Overlay, resize, fullscreen, DPI | 20 transfers | Decision |
|---|---|---|---|---|---|---|
| Windows 11 x64 | win32 | pending | pending | pending | pending | pending |
| Ubuntu 24.04 x64 | X11 | pending | pending | pending | pending | pending |
| Ubuntu 24.04 x64 | Wayland | pending | pending | pending | pending | pending |

Record exact hardware, GPU, driver, compositor, Go/MyGo/libmpv versions, fixture
rate, render size and commands beside these rows. Distinguish X11 from Wayland.
The step-by-step manual checklist is
[swspike-manual-checklist.md](../../release/swspike-manual-checklist.md).

## Agreed thresholds (provisional)

- Every selected case: source cadence within ±5% while the media clock keeps up.
- 1080p30: dropped frames ≤ 1%, process CPU ≤ 2 logical cores, peak RSS ≤ 600 MB.
- 1080p60: process CPU ≤ 3 logical cores.
- 720p30: process CPU ≤ 1 logical core.
- Main-thread heartbeat p95 ≤ 100 ms. The heartbeat is a queued main-thread
  callback sampled every 100 ms; it measures UI stalls, not decode latency.
- The UI stays responsive to overlay input: 20 manual clicks over moving video
  must all reach their controls, with no visible freeze. `Bitmap.Update` itself
  only swaps a pointer (measured around 2 µs on this host); the GPU upload
  happens on the following draw, so the spike makes no numeric upload claim.
- 20 transfers: one engine, one client, one render context, no additional
  `Play`/`loadfile`, and no audio stop caused by the transfer.
- Aspect ratio, resize, fullscreen and DPI must be visually correct on each
  target; a screenshot is required.
- A/V sync is assessed manually. The spike does not expose mpv's `avsync`
  property, so no numeric A/V-sync claim is made.

The spike records a main-thread heartbeat and the publish callback duration.
Manual pointer-click latency remains a required platform check.

## Decision rules

- **GO** for a target only when every selected case meets the thresholds, the
  overlay is clickable over moving video, pause/resume and 20 transfers pass, and
  the platform is recorded with hardware and session type.
- **CONDITIONAL GO** when 720p60 and 1080p30 pass but 1080p60 fails, or when one
  compositor (for example Wayland) is still unverified. Production must cap the
  claimed mode and keep the platform marked conditional.
- **NO-GO** when 1080p30 fails, the UI cannot keep the overlay responsive, a
  transfer reloads the stream, or the target cannot keep one client/context.
  NO-GO blocks production integration and keeps the platform on the honest
  "presentation unsupported" message.

Provisional dispositions:

| Platform | 720p60 | 1080p30 | 1080p60 | Overall |
|---|---|---|---|---|
| macOS (supplementary) | pass | borderline (28.1 fps soak) | fail | CONDITIONAL; not a production path |
| Windows 11 x64 | pending | pending | pending | flagged implementation only |
| Ubuntu 24.04 X11 | pending | pending | pending | flagged implementation only |
| Ubuntu 24.04 Wayland | pending | pending | pending | flagged implementation only |

The supplementary macOS result is therefore **CONDITIONAL** at best: 720p60
passes, 1080p30 passes at 20 s but misses cadence in the 10-minute soak, and
1080p60 fails. macOS production already uses the native bridge, so this does not
select a macOS production path. The Windows/Linux flagged adapter is code
evidence only; its target rows still decide GO, CONDITIONAL GO or NO-GO.

## Alternatives considered

1. **Port the NSOpenGLView bridge.** Not portable; Windows and Linux need
   different native contexts and hit-testing rules.
2. **Native texture/GPU interop per platform.** Potentially zero-copy, but MyGo
   exposes no portable NativeTexture contract. It would need separate Direct3D 11
   and OpenGL/Wayland backends and a new presentation boundary. Out of scope for
   this spike; compare only if software is NO-GO.
3. **MyGo `ui/video` system decoders.** They exist on Windows and Linux, but they
   are a different media stack and a separate product decision. The product
   contract is libmpv plus one session.
4. **Lower render size or frame-rate cap.** Rendering 1080p60 at 1280x720 did not
   recover the target cadence on this host. A 1080p30 cap is the only measured
   software fallback; it must be advertised honestly.
5. **WebView or external mpv.** Rejected by `AGENTS.md`.

## Risks and open items

- Software H.264 decode, not the bitmap upload, limits 1080p60 on the test host.
- Alpha filling and a full-frame RGBA upload cost memory bandwidth; the spike
  records the render duration but not GPU texture-upload time separately.
- One bitmap is referenced by the main and floating windows. It worked on macOS;
  Windows/Linux must prove the same object in two MyGo windows does not upload or
  tear incorrectly.
- Wayland and X11 may differ in resize, DPI and panel behaviour.
- `CapturePage` is not reliable for floating-panel text; use an OS screenshot.
- No Windows/Linux GUI evidence exists in this development environment. The
  target runs are the remaining gate and must not be replaced by cross-compilation
  or CI unit tests.
- The production adapter adds a software path and promotes it on windows/amd64,
  but does not satisfy the target decision by itself. Installers, hardware
  decode, HDR and recording remain out of scope.

## Consequences

- The repository gains an experimental command, a production adapter and an
  optional UI picture seam. Windows amd64 default playback now uses the software
  path; macOS native playback is unchanged and Linux stays flagged until its own
  desktop QA is recorded.
- The headless native CI script now also requires
  `TestIntegrationSoftwareRender`; the next Linux and Windows CI run must pass it
  before those targets have even this partial evidence. The test proves the
  pinned runtime creates a software context and returns opaque frames; it does
  not prove a window, overlay or compositor.
- If the target runs are NO-GO, `cmd/swspike` and the presenter stay a measured
  experiment; production keeps the current unsupported message and dependent work
  stays blocked.
