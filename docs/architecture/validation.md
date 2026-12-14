# Validation

This page records what has actually been exercised and what remains unverified.
Raw capture files, logs and machine-specific artifacts are not distributed with
the repository.

## Tested configuration

| Item | Value |
|---|---|
| Hardware | Apple Silicon, M3 |
| OS | macOS 27.0.1 |
| UI toolkit | MyGo 0.9.0 |
| Playback | libmpv via the bundled LGPL runtime |
| Go | 1.27.3 |
| Video output | retained OpenGL view under MyGo's surface |

Results apply to this configuration. They are not a claim about Intel Macs,
other Apple Silicon models, other macOS versions or every display setup.

## Headless engine verification (#54)

The headless subset was exercised on the same Mac. It uses the bundled LGPL
runtime, `vo=null`/`ao=null` and an original synthetic MPEG-2/MP2 HLS fixture;
it does not open a window.

| Item | Value |
|---|---|
| OS / architecture | macOS 27.0.1 / arm64 |
| Go | 1.27.3 |
| Runtime | mpv 0.42.0, FFmpeg 9.0.2, client API 2.6 (`libmpv.2.dylib`) |
| Command | `MUMU_MPV_LIBRARY=... MUMU_MPV_INCLUDE=... bash packaging/qa/test-headless.sh` |
| Fixture | `internal/player/libmpv/testdata/synthetic.mpegts` |

Executed and passed:

- `TestIntegrationEngineCreateLoadStop`: real decode, video and audio metadata,
  volume, mute, pause holding the position, resume progress, cancellation,
  stop, idempotent close and closed-engine errors.
- `TestIntegrationPlaybackHeaders`: the sanitized `User-Agent` and `Referer`
  reached the server; a `Cookie` header did not.
- `TestIntegrationPlaybackAddressPolicy`: the strict policy refused loopback
  without a request, explicit consent reached the fixture, and consent did not
  leak to the next source.
- `TestIntegrationLoaderRecovery`: wrong architecture, incompatible API and a
  missing-symbol runtime each failed without publishing state; the same process
  then loaded a valid runtime and created a client.
- `TestIntegrationABI`: a C probe compiled against the pinned headers matched
  `unsigned long`, event, node and byte-array sizes and offsets.

Observed fixture metadata: `video=MPEG-2 video`, `audio=mp2`,
`dimensions=160x90`, `vo=null`, `ao=null`. The ABI probe reported
`[8 24 16 16 8 24 8 16 32 8]` for the ten sizes and offsets.

The runtime log and failure messages identify only `libmpv.2.dylib`, not its
absolute directory, and the test output above was reduced accordingly.

The Linux AMD64 and Windows AMD64 jobs in
[`.github/workflows/headless.yml`](../../.github/workflows/headless.yml) build the
same pinned sources with SHA-256 verification, run the same required tests and
upload `headless-evidence-*` artifacts. CI run `46364125995` on 2026-11-30
completed both targets:

| Target | Runtime | Required result |
|---|---|---|
| `linux/amd64` | mpv 0.42.0, FFmpeg 9.0.2, client API 2.6 (`libmpv.so.2`) | engine/header/address-policy tests, loader recovery and ABI probe passed; ABI `[8 24 16 16 8 24 8 16 32 8]` |
| `windows/amd64` | mpv 0.42.0, FFmpeg 9.0.2, client API 2.6 (`libmpv-2.dll`) | engine/header/address-policy tests, loader recovery, ABI probe and Windows DLL-search test passed; ABI `[4 24 16 16 8 24 8 16 32 8]` |

The same run passed the root unit/race suites on Windows, including Windows
file URL normalization and the deferred engine mute assertion. These results
prove the headless engine, loader, proxy and control paths only; they do not
prove a Windows or Linux player window. Manual macOS window playback and PiP
were not re-run for this issue.

## Software-rendering spike (#55)

The software render port and the isolated `cmd/swspike` were exercised on the
same Mac. This is supplementary evidence: it is not a Windows or Linux GUI run,
and it does not select the production presentation path. The target decision is
in [ADR 0001](adr/0001-software-rendering.md).

| Item | Value |
|---|---|
| OS / architecture | macOS 27.0.1 / arm64 |
| Hardware | MacBook Air, Apple M3, 8 GB |
| Go / MyGo | 1.27.3 / 0.9.0 |
| Runtime | pinned LGPL libmpv 0.42.0, FFmpeg 9.0.2, client API 2.6 |
| Video output | `vo=libmpv`, software render context (`sw`, `rgb0`) |
| Fixture | `tools/hlsfixture`, original synthetic H.264/AAC |

Automated gate:

```sh
MUMU_MPV_LIBRARY="$PWD/build/issue54-runtime" \
MUMU_MPV_INCLUDE="$PWD/build/runtime-src/mpv-0.42.0/include" \
  bash packaging/qa/test-headless.sh
```

`TestIntegrationSoftwareRender` passed in that run: the fixture reported
`160x90`, three rendered frames and 16 distinct colors, all pixels opaque. The
headless script now requires this test on macOS, Linux AMD64 and Windows AMD64.
That test proves the SW context and pixels only; it opens no window.

Spike runs below are 20 s, muted, one fixture at a time, `--render-size source`.
Cadence is presented frames over the time from first presentation to finish.

| Case | Cadence | CPU (one core) | Peak RSS | Render avg / p95 | Drops (no-free / coalesced) |
|---|---:|---:|---:|---:|---:|
| 720p60 | 60.0 fps | 81.3% | 209.7 MB | 16.65 / 20.49 ms | 0 / 2 |
| 1080p30 | 29.1 fps | 88.1% | 235.4 MB | 33.30 / 47.99 ms | 0 / 2 |
| 1080p60 | 40.1 fps | 118.5% | 264.0 MB | 25.44 / 39.58 ms | 0 / 2 |
| 1080p60, render 1280x720 | 38.3 fps | 102.6% | 217.7 MB | 24.18 / 37.81 ms | 1 / 3 |
| 1080p30, 10 min soak | 28.1 fps | 86.7% | 222.0 MB | 33.57 / 38.96 ms | 9 / 35 |

Observed on this host:

- The 10-minute 1080p30 soak presented 16,846 frames, 9 no-free drops
  (0.05%), 35 coalesced wakeups, media time 597.2 s over 600 s wall, and main-thread
  heartbeat p95 0.09 ms / max 1.7 ms. The 20 transfers spanned 22 s to
  403 s with one generation and one episode. Its 28.1 fps cadence is 6.3% below
  the 30 fps source, so the soak misses the provisional ±5% cadence rule even
  though the drop, CPU, RSS and heartbeat results pass.
- 20 automated Watch/PiP transfers kept one generation and one episode, one
  presenter and one render context. There was no deliberate stream reload.
- Pause held the last bitmap frame and stopped audio. The spike uses the same
  controller resume path already verified in production; it adds no seek or
  reload path.
- The overlay, scrims and transport controls rendered above the moving picture;
  a paused capture shows readable chrome. Actual pointer clicks over the picture
  remain a manual check (the UI tester covers hit testing without a real window).
- A 10 s run with four transfers recorded main-thread heartbeat p95 0.08 ms and
  max 176 ms; the 10-minute soak recorded p95 0.09 ms and max 1.7 ms. The one-off
  startup/window-creation sample is excluded from the steady-state picture. The
  queued callback metric is a stall proxy, not an input-latency measurement.
- The floating panel's real screen output showed its icons and labels correctly.
  `Window.CapturePage` of that panel produced glyph placeholders twice, so panel
  text must be evidenced with an OS screenshot, not the content capture.
- 1080p60 did not meet cadence; lowering the render size to 1280x720 did not
  recover it. The software decode/render pipeline is the limit on this host.

Pending target evidence, not claimed:

| Target | Session | Status |
|---|---|---|
| Windows 11 x64 | win32 | not run |
| Ubuntu 24.04 x64 | X11 | not run |
| Ubuntu 24.04 x64 | Wayland | not run |

No Windows or Linux player window, overlay, resize, fullscreen, DPI, PIP or
compositor result exists in this repository yet. Cross-compilation and the
headless SW test are not substitutes for those runs.

## Software presentation (#56)

The production adapter was exercised by unit and cross-build checks. It is the
default presentation on windows/amd64 and stays behind `mumu_swpresent` on
linux/amd64. It is not target evidence.

| Item | Value |
|---|---|
| Package | `internal/video/software.go`, `internal/app/surface.go` |
| Build tag | none on `windows/amd64`; `mumu_swpresent` on `linux/amd64` |
| Targets compiled | `windows/amd64` (default), `linux/amd64` (tagged) |
| Render size | initial 1280x720; source follow capped at 1920x1080 |
| Decoding | software (`hwdec=no`) |
| UI | one Go bitmap shared by Watch and PiP |

Executed:

- Unit tests for the software surface: frame ownership, visibility, source-size
  cap, stale generation, renderer error, close order.
- Unit tests for the app: presentation start failure, renderer teardown, one
  bitmap, Watch/PiP UI picture states and contain-fit.
- Cross-compiled test binaries for Windows AMD64 default and Linux AMD64 with
  the tag.
- Cross-builds of `cmd/mumu` for both targets and tag variants.
- Default Linux tests still refuse Play; Windows default tests report software
  presentation.

Not run:

- Any Windows or Linux GUI session, HLS/MPEG-TS fixture, audible audio,
  overlay click, resize, fullscreen, DPI, PiP transfer or shutdown.
- One bitmap shared by two MyGo windows on Windows/Linux.
- X11 and Wayland behavior.

Default Linux still reports `ModeUnsupported`; Windows default reports
`ModeSoftware`. The promotion is not a release support claim; the target
checklist remains the gate.

## Windows packaging (#57)

The Windows x64 packaging path is implemented: pinned MSYS2 UCRT64 runtime,
PE/import-closure verification, NSIS installer, portable archive, diagnostics
and a clean-install smoke script. It has not yet produced a recorded run on this
machine. The first Windows CI run and the native x64 manual QA are the evidence
that will be entered here; a green cross-build or a macOS-local package is not a
substitute.

Pending:

- Windows 11 x64 native install, offline launch, diagnostics, upgrade,
  uninstall, portable and SmartScreen observation.
- Windows 10 22H2 run, or an explicit “not verified” status.
- Windows default software GUI playback, pause/PiP, resize, fullscreen, DPI and
  shutdown.
- Missing `libmpv` and `Sqlitecore.dll` behavior on a clean machine.

## Linux packaging (#58)

The Linux x64 packaging path is implemented: pinned Ubuntu 22.04 runtime build
(glibc 2.35), flat SONAME closure with `$ORIGIN` runpaths, ELF/glibc/dependency
verification, DEB/RPM/tarball/PKGBUILD artifacts, diagnostics and a container
install matrix.

Recorded by `.github/workflows/linux.yml` on PR #71, commit `0e25759`:

- The pinned runtime built on Ubuntu 22.04: libmpv 0.42.0, FFmpeg 9.0.2,
  libplacebo 7.387.0, libass 0.17.5, glibc 2.35, maximum GLIBCXX 3.4.29.
- `tools/linpackage` verified the default and `mumu_swpresent` stages: 15
  libraries, 35,517,016 bytes, SONAME and dependency closure, glibc baseline,
  declared packages, desktop entry, icon, notices and checksums.
- The distribution runtime passed the loader, ABI, header and software-render
  tests in `packaging/qa/test-headless.sh`.
- Clean containers installed the package, verified the runtime manifest hashes
  and runtime load with `--diagnostics`, upgraded from a synthetic 0.0.9,
  relaunched offline, uninstalled and kept the library:
  - Ubuntu 22.04 and 24.04 (DEB)
  - Debian 12 (DEB)
  - Fedora 43 (RPM)
  - Arch Linux at the recorded image digest (PKGBUILD)
  - Ubuntu 22.04 tarball with `install.sh`, including a home path with a space
    and non-ASCII characters
- Ubuntu 24.04 needs `libasound2t64 | libasound2`; the reverse order selected
  `liboss4-salsa-asound2`, an OSS4 stub without `snd_pcm_get_chmap@ALSA_0.9`.

Not run:

- Any Linux GUI session, X11/Wayland playback, audio, overlay, resize,
  fullscreen or PiP. Container installs are not GUI proof.
- A native Linux desktop install, upgrade and uninstall by hand; the container
  rows cover package-manager and `install.sh` upgrade and uninstall only.
- The default build still refuses Play; `mumu_swpresent` is QA-only until #56
  records the Ubuntu presentation evidence and the tag is promoted.

## Native shell cross-platform (#59)

The shell paths were audited against pinned MyGo 0.9.0 and covered with
platform-parameterized tests. No Windows or Linux GUI session was available on
this machine; the target checks remain pending.

Automated on this Mac (macOS 27.0.1 / arm64, Go 1.27.3):

- `go test ./...` and `CGO_ENABLED=0 go test ./...` passed. The changed
  packages (`internal/localpath`, `internal/ui`, `internal/app`,
  `internal/playlist`, `internal/storage` and `internal/catalog`) also passed
  `go test -race`.
- `go vet ./...`, `go tool mygo vet .`, `gofmt -l ./cmd ./internal ./tools
  third_party/go-mpv`, `third_party/go-mpv` vet/tests and all six cross-build
  targets passed.
- `golangci-lint` was not installed on this machine; CI remains the lint gate.
- `go test -c` compiled the UI, app, playlist, storage and localpath test
  binaries for `windows/amd64` and `linux/amd64`. This is compile evidence, not
  a run.

Covered behavior:

- `file://` conversion for Windows drive and UNC paths, including a path with
  spaces, before `filepath.Abs`.
- Platform shortcut labels: `⌘,`/`⏎` on macOS, `Ctrl,`/`Enter` elsewhere; the
  binding still uses `ui.Cmd`.
- Neutral local-copy and storage-permission wording.
- Native theme source mapping and `light-dark(...)` window background.
- PiP pointer tracking over its chrome, including the idle deadline reset.
- PiP window shortcuts inside the shell's Themed wrapper, including P without a
  focused control.
- PiP geometry recentering when a saved display scale changes.

Not run:

- Fresh launch, country selection, search, import, favorites, history and
  settings on Windows x64 or Ubuntu X11/Wayland.
- Real keyboard focus, native file dialogs, light/dark/system titlebar,
  100/125/150/200% DPI, monitor moves, fullscreen, minimize/restore, PiP
  always-on-top and compositor behavior on those targets.
- Native assistive technology on any platform.

The per-platform status is in the [platform support matrix](../ux/platform-support.md).
The manual checklist is in [Testing](../release/testing.md).

## Verified behavior

- Native MyGo window with embedded libmpv video; no WebView and no external mpv
  window.
- One logical playback session, one retained native view and one render context
  across Watch and PiP transfers.
- Watch playback with video and audio, pause, live-edge resume and bounded
  recovery.
- PiP enter, return and close without a deliberate stream reload.
- Resize, fullscreen, drag, minimize/hide, Spaces and another app's fullscreen
  observed on the tested Mac.
- Successful package build with the bundled runtime and SQLite native module.
- Local SQLite persistence for sources, favorites, recent channels and settings.
- Source import, validation and atomic refresh on the tested configuration.

## Known gaps

- No 60-minute or longer soak run with recorded results.
- No Windows or Linux software-rendering player window, overlay or compositor
  evidence yet; see ADR 0001. The production adapter is code evidence only, even
  where windows/amd64 uses it by default.
- No Windows/Linux shell GUI evidence for navigation, keyboard labels, dialogs,
  DPI, appearance, PiP chrome or window controls; see #59.
- No per-process GPU, energy or thermal attribution.
- No frame-perfect presentation or zero-copy rendering claim.
- No broad codec, provider, DRM or authenticated-source coverage.
- Sleep/wake and multi-display behavior are not established.
- The bundled runtime has no VideoToolbox interop and decodes in software.
- Native macOS accessibility, contrast and reduced-motion checks remain part of
  release QA.
- Downloaded-DMG Gatekeeper flow and a clean second Mac are not recorded.

## Reproducing checks

The repository keeps reproducible commands in [Testing](../release/testing.md).
A skipped integration test is not a passing result. Claims about playback
require a real macOS run with a supported runtime and an authorized fixture.
