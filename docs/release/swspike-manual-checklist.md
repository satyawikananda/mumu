# Manual acceptance checklist: software-rendering spike (#55)

This checklist is for the Windows 11 and Ubuntu 24.04 runs of `cmd/swspike`.
It is deliberately separate from the macOS supplementary evidence. A checked
box means the result was observed on that target and saved beside the JSON; a
pending target is not a pass.

Decision terminology is in
[ADR 0001](../architecture/adr/0001-software-rendering.md).

## 0. Prepare the target

Record once per machine/session:

- [ ] OS build, CPU, RAM, GPU and driver.
- [ ] Session: Windows `win32`, Ubuntu X11, or Ubuntu Wayland.
- [ ] Go version (`go version`) and MyGo version (`go list -m github.com/egoist/mygo`).
- [ ] libmpv version and client API from the JSON, or the runtime path.
- [ ] Display scale: 100%, 125% or 150%.
- [ ] Set `MUMU_SPIKE_GPU` to the GPU/driver string so it lands in the JSON.

Build both programs from the repository root:

```sh
# Linux
go build -o build/swspike ./cmd/swspike
go build -o build/hlsfixture ./tools/hlsfixture
```

```powershell
# Windows PowerShell
go build -o build\swspike.exe .\cmd\swspike
go build -o build\hlsfixture.exe .\tools\hlsfixture
```

Runtime requirements:

- [ ] libmpv client API is 2.1 or newer, and the path is absolute.
- [ ] Linux has the GTK 3 runtime MyGo needs; Windows has no extra MyGo runtime.
- [ ] If no matched runtime exists, build the CI-only one with
  `bash packaging/qa/build-headless-runtime.sh` and point
  `MUMU_MPV_LIBRARY` at `build/headless-runtime/lib`.

## 1. First smoke run (720p30)

Start one fixture. Leave it running; do not start a second fixture during a
measurement.

```sh
go run ./tools/hlsfixture -resolution 720 -rate 30 -port 18765 -seconds 3600
```

Wait for `READY`, then run a short smoke test in a second terminal:

```sh
# Linux X11; use GDK_BACKEND=wayland for the Wayland run.
MUMU_MPV_LIBRARY=/absolute/path/to/libmpv GDK_BACKEND=x11 \
  ./build/swspike \
  --url http://127.0.0.1:18765/index.m3u8 \
  --duration 10s --transfers 2 --transfer-interval 1s \
  --muted --audio-output null \
  --debug
```

```powershell
$env:MUMU_MPV_LIBRARY = "C:\absolute\path\to\libmpv"
.\build\swspike.exe --url http://127.0.0.1:18765/index.m3u8 `
  --duration 10s --transfers 2 --transfer-interval 1s `
  --muted --audio-output null --debug
```

- [ ] Window opens; video appears within 5 seconds.
- [ ] Moving the pointer reveals chrome; moving again after idle hides it.
- [ ] No crash, no black frame and no "no software frame" error.
- [ ] PiP opens and returns once without stopping playback.
- [ ] Repeat once unmuted (drop `--muted --audio-output null`) to prove the audio path.

## 2. Benchmark matrix

Use 60 seconds per case. Restart the fixture for each resolution/rate. One
fixture and one spike at a time.

```sh
# Example for 1080p60. Change -resolution, -rate, fixture port and file names.
go run ./tools/hlsfixture -resolution 1080 -rate 60 -port 18765 -seconds 3600
```

```sh
MUMU_MPV_LIBRARY=/absolute/path/to/libmpv GDK_BACKEND=x11 \
  ./build/swspike \
  --url http://127.0.0.1:18765/index.m3u8 \
  --duration 60s --render-size source \
  --transfers 20 --transfer-interval 500ms \
  --json build/sw-evidence/ubuntu-x11-1080p60.json \
  --capture build/sw-evidence/ubuntu-x11-1080p60.png
```

Cases:

- [ ] 720p25, 720p30, 720p60.
- [ ] 1080p25, 1080p30, 1080p60.
- [ ] Each case writes JSON with `render_width`/`render_height`, `cadence_fps`,
  `frames`, `resources`, `ui`, `session_type`, `gdk_backend` and `transfers_log`.
- [ ] The media clock keeps up: `realtime_factor` is approximately 1.0.

Thresholds per checked case:

| Check | Required |
|---|---|
| Source cadence | within ±5% of the fixture rate while playing |
| 1080p30 dropped frames | ≤1% |
| 1080p30 CPU | ≤2 logical cores |
| 1080p30 peak RSS | ≤600 MB |
| 720p30 CPU | ≤1 logical core |
| 1080p60 CPU | ≤3 logical cores |
| Main-thread heartbeat p95 | ≤100 ms |

Notes:

- `render_avg_ms` is the libmpv render call; it excludes the GPU texture upload.
- `dropped_coalesced_estimate` is an estimate from update callbacks, not a
  decoder drop counter.
- 1080p60 may fail; record it rather than hiding it.

## 3. Ten-minute soak

- [ ] 1080p30, `--duration 600s`, `--transfers 20 --transfer-interval 20s`,
  fixture duration at least 660 seconds.
- [ ] One generation and one episode across all 20 transfers.
- [ ] No growing RSS trend; peak RSS from the JSON.
- [ ] No render failure, no frame freeze and no audio stop.
- [ ] Cadence and heartbeat meet the thresholds above.

```sh
go run ./tools/hlsfixture -resolution 1080 -rate 30 -port 18765 -seconds 660
MUMU_MPV_LIBRARY=/absolute/path/to/libmpv GDK_BACKEND=x11 \
  ./build/swspike \
  --url http://127.0.0.1:18765/index.m3u8 \
  --duration 600s --transfers 20 --transfer-interval 20s \
  --muted \
  --json build/sw-evidence/ubuntu-x11-1080p30-soak.json
```

## 4. Manual interaction

Run these while 1080p30 plays. Record each result and capture evidence.

- [ ] Move the pointer over moving video; chrome appears over the picture.
- [ ] Click Pause; the frame freezes and audio stops.
- [ ] Click Play; playback reconnects at the live edge (it must not seek back to
  the paused position).
- [ ] Click Mute/Unmute and change volume; the controls respond over the picture.
- [ ] Enter PiP; the same channel and audio continue. The floating window shows
  its actual chrome, not just a blank rectangle.
- [ ] Return from PiP; the same session continues in the main window.
- [ ] Close PiP; playback stops and the app exits cleanly.
- [ ] Resize the window through small, medium and large sizes; the picture keeps
  its aspect ratio and the chrome stays aligned.
- [ ] Enter fullscreen and back; controls remain clickable over the picture.
- [ ] Repeat with display scaling 100% and 125/150%; text, focus rings and
  pointer targets stay usable.
- [ ] Click every visible control at least once over moving video; none is
  swallowed by the picture.
- [ ] Run `--transfers 20` and manually enter/return several times. The JSON has
  one generation and one episode.

## 5. Evidence to save

Name files by target and session, for example:

```text
build/sw-evidence/windows-720p30.json
build/sw-evidence/windows-720p30.png
build/sw-evidence/ubuntu-x11-720p30.json
build/sw-evidence/ubuntu-wayland-720p30.json
```

- [ ] Each JSON is beside the command that produced it.
- [ ] Each main-window capture uses `--pause-at` so chrome is visible.
- [ ] The PiP screenshot is an OS screenshot. `Window.CapturePage` produced
  glyph placeholders for the floating panel on macOS.
- [ ] Record untested cases explicitly. Cross-compilation, a skipped test and a
  screenshot of a black window are not evidence.

## 6. Accept or reject

- [ ] **GO** only if every selected benchmark meets its thresholds, the manual
  interaction checks pass, and the 20-transfer/soak evidence is recorded for
  that OS/session.
- [ ] **CONDITIONAL GO** if 720p60 and 1080p30 pass but 1080p60 fails, or one
  compositor is still unverified. Cap the claimed mode and keep the platform
  conditional.
- [ ] **NO-GO** if 1080p30 misses its thresholds, overlay input is unreliable, a
  transfer reloads the stream, or more than one client/render context appears.
- [ ] Update the target table in ADR 0001 and the validation page with the exact
  command, hardware, session type, JSON values and decision.
- [ ] Do not change production presentation to the software path on a
  CONDITIONAL or NO-GO result. The `mumu_swpresent` build is a code path for
  this evidence; it is not a release support claim and must stay opt-in until
  the target table is recorded.

Local macOS reference only: 720p60 passed cadence (60.0 fps), 1080p30 passed a
20 s run (29.1 fps) but its 10-minute soak averaged 28.1 fps (6.3% below 30) and
missed the ±5% cadence rule; 1080p60 failed (40.1 fps). These are not target
results.

## 7. Free or low-cost environments: what the result can prove

The target issue asks for Windows x64 and Linux x64. An Apple Silicon Mac
cannot natively run either x64 target. The following options are useful, but
only some can support a GO decision:

| Option | x64 target? | GUI? | Valid for GO? | Limit |
|---|---|---|---|---|
| UTM (free, open source) + Ubuntu 24.04 x86_64, Emulate mode | yes | yes | No | QEMU TCG is roughly 3-20x slower; no usable GPU acceleration. Functional smoke only. |
| UTM + Windows 11 ARM64, Virtualize mode + Prism x64 emulation | ARM host; x64 app emulated | yes | No | Not a Windows x64 baseline; Prism performance and D3D11 path differ. Functional only. |
| Oracle Cloud Always Free AMD micro | yes | X11 via VNC | No | 1/8 OCPU and 1 GB RAM; too weak for video/cadence thresholds. |
| Google Cloud Always Free e2-micro | yes | X11 via VNC | No | 2 shared vCPU and 1 GB RAM in selected US regions; too weak. |
| GitHub Actions Windows/Ubuntu runner | yes | automated capture only | CONDITIONAL at best | No real compositor, GPU or interactive desktop session; Xvfb/Weston are not a desktop. |
| Short paid desktop VM (Azure/GCP/AWS, 2-4 vCPU) | yes | yes | Yes, if recorded specs meet the thresholds | Costs a few dollars for 1-2 hours; Windows license included by the provider. |

Use UTM, the free cloud micro instances or CI smoke for functional checks
(overlay, PiP, resize, capture). Do not use them to claim a performance GO.
A paid desktop VM for one or two hours is the cheapest credible path to close
the Windows x64 and Linux x64 acceptance criteria without owning the hardware.
