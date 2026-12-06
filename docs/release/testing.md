# Testing and release

This page combines the repeatable QA matrix and the release checklist. Commands
are the record; local log files stay out of git.

## Test machine

| Item | Value |
|---|---|
| Hardware | MacBook Air, Apple M3 |
| Memory | 8 GB |
| OS | macOS 27.0.1 |
| Go | 1.27.3 |
| MyGo | 0.9.0 |
| libmpv | 0.42.0, LGPL build |
| FFmpeg | 9.0.2, LGPL build |
| Video output | retained OpenGL view |

Results apply to this machine only. They are not a claim about other Apple
Silicon models, Intel Macs or other macOS versions.

## Automated checks

| Check | Command |
|---|---|
| Unit tests | `go test ./...` |
| Race tests | `go test -race ./...` |
| Vet | `go vet ./...` |
| MyGo lifetime vet | `go tool mygo vet .` |
| Formatting | `gofmt -l ./cmd ./internal third_party/go-mpv` |
| Vendored binding | `cd third_party/go-mpv && go vet ./... && go test ./...` |
| Lint | `golangci-lint run ./cmd/... ./internal/...` |
| Headless engine, loader and software render | `MUMU_MPV_LIBRARY=<dir> MUMU_MPV_INCLUDE=<dir> bash packaging/qa/test-headless.sh` |
| Bundle | `make package` |
| Bundle gate | `packaging/macos/verify-app.sh` |
| Cross-build | `GOOS=<os> GOARCH=<arch> CGO_ENABLED=0 go build ./...` |

`golangci-lint` may be absent on a maintainer machine; CI runs it. A skipped
integration test is not a passing result. `packaging/qa/test-headless.sh` fails
when a required native test is skipped or does not run.

The Linux AMD64 and Windows AMD64 headless jobs live in
`.github/workflows/headless.yml`. They build the pinned LGPL runtime from source,
verify its SHA-256 pins, run the required native tests and upload the evidence
artifacts. The macOS ARM64 job runs in `.github/workflows/ci.yml` after
`make package`.

## Manual QA

### Playback and PiP

- Play a permitted live channel: video and audio start unmuted with the saved
  volume.
- Pause holds the frame, stops audio and shows PAUSED. Resume reconnects at the
  live edge without a seek claim.
- Kill the source: bounded retries show an honest countdown; exhaustion offers
  Retry and does not say retrying.
- Enter and leave PiP repeatedly. Confirm one session, one retained view and one
  floating window.
- Close the main window during PiP, then Return. Confirm the main window opens,
  video returns and audio continues.
- Close PiP with no main window: playback stops and the app quits once.
- Quit with PiP open: every window closes and the process exits.
- Move, resize, hide/minimize, switch Spaces and test another app's fullscreen.
- Force a dead stream in PiP: the stale frame disappears and the error is
  readable.

### Watch and chrome

- Leave the pointer still for three seconds while playing: chrome and pointer
  hide together. Move the pointer to restore both.
- Paused, loading, error, drawer, quality menu and focused chrome states never
  hide.
- Open the channel drawer and quality menu over live video: the stream is not
  reloaded and controls stay interactive.
- Confirm the drawer follows the active channel's source, not the last Discover
  country.
- Check Back history, brand-to-Home and the icon-only Control Center action.

### Discover, Library and Settings

- Fresh install opens Discover with no country. No country playlist is fetched
  before a choice.
- Choose a country, scroll the category rail and channel grid, then search. Both
  scroll areas stay bounded.
- Import an M3U URL, a local file and a direct stream. Check preview warnings and
  atomic refresh.
- Toggle favorites, verify the same state in Discover, Watch and Library.
- Click a Library row, then click outside. Only the clicked row may stay active,
  and an outside press clears it.
- Check Dark, Light and System appearance, Start muted and About metrics.
- Run the manual update check. It opens a release page only when one exists.

### Packaging and distribution

- Install the built DMG into `/Applications`, launch it and play a permitted HLS
  channel.
- Run `packaging/qa/sample.sh <pid> 3600 build/qa/soak720` for a soak run and
  repeat at 1080p.
- Fetch the release DMG with `curl`, verify `SHA256SUMS`, attach quarantine with
  `xattr -w com.apple.quarantine 0081` and confirm the Open Anyway flow.
- Confirm a clean second Mac without Homebrew can launch the app.

### Software-rendering spike (Windows/Linux)

The step-by-step acceptance checklist is
[swspike-manual-checklist.md](swspike-manual-checklist.md).

This is the issue #55 experiment, not a production player. It requires Go
1.27.3, the pinned libmpv runtime (or a runtime whose client API is 2.1 or
newer), and FFmpeg for the synthetic fixture. Linux also needs the GTK 3
runtime that MyGo uses; Windows needs no extra MyGo runtime.

Build from source in the repository root:

```sh
# Windows PowerShell
go build -o build/swspike.exe ./cmd/swspike

# Linux
go build -o build/swspike ./cmd/swspike
```

If the machine has no matched native runtime, the CI-only builder can produce
one from the pinned sources. It targets Linux AMD64 and Windows AMD64 only:

```sh
bash packaging/qa/build-headless-runtime.sh
# Linux
export MUMU_MPV_LIBRARY="$PWD/build/headless-runtime/lib"
# Windows MSYS2
export MUMU_MPV_LIBRARY="$(cygpath -w "$PWD/build/headless-runtime/lib")"
```

Start one fixture and leave it running. Use one fixture at a time: several
ffmpeg generators distort the CPU measurements.

```sh
# 720p30; change resolution/rate for each matrix row.
go run ./tools/hlsfixture -resolution 720 -rate 30 -port 18765 -seconds 3600
```

In a second terminal, run the spike with an explicit runtime path:

```sh
# Linux
MUMU_MPV_LIBRARY=/path/to/libmpv-directory \
  ./build/swspike \
  --url http://127.0.0.1:18765/index.m3u8 \
  --duration 60s --transfers 20 --transfer-interval 500ms \
  --json build/sw-evidence/linux-x11-720p30.json \
  --capture build/sw-evidence/linux-x11-720p30.png

# Windows PowerShell
$env:MUMU_MPV_LIBRARY = "C:\path\to\libmpv-directory"
.\build\swspike.exe --url http://127.0.0.1:18765/index.m3u8 `
  --duration 60s --transfers 20 --transfer-interval 500ms `
  --json build\sw-evidence\windows-720p30.json `
  --capture build\sw-evidence\windows-720p30.png
```

Matrix: 720p and 1080p at 25, 30 and 60 fps; 60 s per case, then one 1080p30
soak of at least 10 minutes. Run on Windows 11 x64, Ubuntu 24.04 X11 and Ubuntu
24.04 Wayland. On Linux, select the session explicitly with `GDK_BACKEND=x11` or
`GDK_BACKEND=wayland`; the JSON records `session_type` and `gdk_backend`. Record the session type (`win32`, `x11`, `wayland`), GPU, driver,
CPU and RAM beside the JSON files. Set `MUMU_SPIKE_GPU` to the GPU and driver
string so it lands in the JSON. The spike records `video_output`, cadence,
drops, render timings, CPU, RSS, main-thread heartbeat and transfer generations.

`--render-size source` starts the render context at a provisional 1280x720
because libmpv does not report the decoded size until a render context exists,
then resizes once to the source dimensions. The JSON records the actual
`render_width` and `render_height`.

Use `--pause-at 5s` to hold a frame and keep the chrome visible for a screenshot,
and `--resume-at 8s` to prove the controller returns to the live edge.
Use `--video-output null` for a decode-only baseline. Use `--audio-output null`
for a first smoke on a machine without an audio device, then repeat unmuted for
the audio result. Use `--debug` when a run does not reach the first frame. A
skipped or cross-compiled run is not evidence.

Do not use `Window.CapturePage` output for floating-panel text: it produced
glyph placeholders on macOS. Use an OS screenshot for the PiP chrome.

Manual checks, recorded per run:

1. Play the fixture; move the pointer to reveal chrome; click pause, mute,
   Picture-in-Picture, return-to-window and close. Every control must respond
   over moving video.
2. Pause: the displayed frame must stay still and audio must stop. Resume must
   return to the live edge, not seek back to the paused position.
3. Resize the window through the three reference sizes and fullscreen/back.
   The picture keeps its aspect ratio; the chrome stays aligned and clickable.
4. Repeat with the OS scale at 100% and 125/150% (Windows and Linux). Record the
   scale; check text, focus rings and pointer targets.
5. Run `--transfers 20`; confirm the JSON has one generation/episode and no
   audio stop. Open and close PiP by hand too.
6. Capture the main window while paused and an OS-level screenshot of the PiP
   chrome. Save them beside the JSON evidence.

### Flagged software presentation (#56)

This is the experimental production adapter, not a release claim and not a
substitute for the #55 target runs. A default Windows/Linux build still refuses
Play. Build the app with the opt-in tag:

```sh
# Windows PowerShell
go build -tags=mumu_swpresent -o build\mumu-swpresent.exe ./cmd/mumu

# Linux
go build -tags=mumu_swpresent -o build/mumu-swpresent ./cmd/mumu
```

Run the same authorized HLS and MPEG-TS fixtures with the pinned libmpv runtime.
Import the fixture URL with explicit private-host consent when it is loopback;
do not weaken the source policy for QA.

Record per target (Windows 11 x64 `win32`, Ubuntu 24.04 X11, Ubuntu 24.04
Wayland):

1. Video and audible audio; no `vo=null` fallback.
2. Pause holds the last frame and stops audio; Resume returns to the live edge.
3. Overlay, drawer, quality and Control Center remain clickable above moving
   video.
4. Resize through the reference sizes, fullscreen and OS scale 100/125/150%;
   aspect ratio stays correct.
5. Twenty Watch/PiP transfers keep one generation, one episode, one presenter
   and one render context; no stream reload and no audio stop.
6. Close main window during PiP, Return/P, Close/Esc, Cmd+Q equivalent, and a
   failed stream/retry.
7. Shutdown releases the presenter before the engine; no stale frame, leak or
   deadlock.

A result is not a pass when a check is skipped. Record the OS, architecture,
MyGo/libmpv versions, GPU/driver, session type, commands and screenshots. Do not
check #56 acceptance criteria until the run is attached to the issue.

## Known gaps

- No recorded 60-minute soak at 720p and 1080p.
- No Windows/Linux GUI run of the `mumu_swpresent` production adapter; the
  default build still refuses Play there.
- No per-process GPU, energy or thermal attribution.
- Sleep/wake, multi-display and network transitions are not established.
- The bundled runtime has no VideoToolbox interop and decodes in software.
- Downloaded-DMG Gatekeeper flow and a clean second Mac are not recorded.
- Full screen-reader, contrast and reduced-motion review remains open.

## Release checklist

### Before tagging

- [ ] `go test ./...`
- [ ] `go test -race ./...`
- [ ] `go vet ./...`
- [ ] `go tool mygo vet .`
- [ ] `gofmt -l ./cmd ./internal third_party/go-mpv` prints nothing
- [ ] `cd third_party/go-mpv && go vet ./... && go test ./...`
- [ ] `MUMU_MPV_LIBRARY=<runtime> MUMU_MPV_INCLUDE=<headers> bash packaging/qa/test-headless.sh`
- [ ] `golangci-lint run ./cmd/... ./internal/...`
- [ ] `make package`
- [ ] `packaging/macos/verify-app.sh` passes
- [ ] `Contents/Resources/libSqlitecore.dylib` exists next to `libmpv`
- [ ] `spctl -a` rejects the unsigned app, as expected
- [ ] Manual QA items that can run are recorded
- [ ] `THIRD_PARTY_NOTICES.md` matches the runtime manifest
- [ ] `packaging/macos/mpv-runtime.json` hashes still match
- [ ] No Homebrew path appears in `otool -L`
- [ ] The DMG mounts and the app inside passes `codesign --verify --deep --strict`

### Artifacts

- [ ] `mumu-<version>-arm64.dmg`
- [ ] `mumu-libmpv-<version>-arm64.tar.gz`
- [ ] `mumu-libmpv-<version>-arm64-src.tar.gz`
- [ ] `SHA256SUMS`
- [ ] `latest.json`
- [ ] `THIRD_PARTY_NOTICES.md`

### Release notes

- [ ] Version and minimum macOS 13.0
- [ ] Apple Silicon only; Intel is not supported in v0.1
- [ ] Unsigned: System Settings > Privacy & Security > Open Anyway
- [ ] SHA-256 verification instructions
- [ ] LGPL runtime source link
- [ ] Known limitation: no VideoToolbox interop in this runtime
- [ ] Known limitation: no notarization
