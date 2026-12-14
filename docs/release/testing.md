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
| Lint | `golangci-lint run ./cmd/... ./internal/... ./tools/linpackage/...` |
| Headless engine, loader and software render | `MUMU_MPV_LIBRARY=<dir> MUMU_MPV_INCLUDE=<dir> bash packaging/qa/test-headless.sh` |
| Bundle | `make package` |
| Bundle gate | `packaging/macos/verify-app.sh` |
| Windows package | `go run ./tools/winpackage all -stage build/windows-amd64 -version <version>` |
| Windows smoke | `packaging/windows/test-install.ps1 -Stage build/windows-amd64` |
| Windows one-liner | `packaging/windows/test-install-script.ps1 -Stage build/windows-amd64` |
| Linux runtime | `bash packaging/linux/build-lgpl-runtime.sh` |
| Linux package | `bash packaging/linux/package.sh` |
| Linux stage gate | `go run ./tools/linpackage all -stage build/linux-amd64 -version <version>` |
| Linux container install | `bash packaging/linux/test-install.sh <deb\|rpm\|arch\|tar> build/linux-amd64` |
| Cross-build | `GOOS=<os> GOARCH=<arch> CGO_ENABLED=0 go build ./...` |

`golangci-lint` may be absent on a maintainer machine; CI runs it. A skipped
integration test is not a passing result. `packaging/qa/test-headless.sh` fails
when a required native test is skipped or does not run.

The Linux AMD64 and Windows AMD64 headless jobs live in
`.github/workflows/headless.yml`. They build the pinned LGPL runtime from source,
verify its SHA-256 pins, run the required native tests and upload the evidence
artifacts. The macOS ARM64 job runs in `.github/workflows/ci.yml` after
`make package`.

`.github/workflows/windows.yml` builds the pinned Windows runtime in MSYS2
UCRT64, packages the default stage with the software presentation path, verifies
the PE closure and runtime manifest, runs the clean-install smoke test and
uploads the installer, portable archive, runtime/source archives and checksums.
It is not a release workflow.

`.github/workflows/linux.yml` builds the pinned runtime in the Ubuntu 22.04
container from `packaging/linux/builder.json`, packages the default and
`mumu_swpresent` stages, verifies the ELF closure and runtime manifest, runs
`packaging/qa/test-headless.sh` against the distribution runtime, and installs
the DEB, RPM, PKGBUILD and tarball in clean containers. The containers check
installation, desktop files, the bundled runtime, upgrade, offline launch,
uninstall and data preservation. They are not GUI proof. On the first recorded
matrix (PR #71, commit `0e25759`), the runtime build, both stages, the headless
tests and all six container rows passed.

```powershell
# Windows runner or clean VM
go tool mygo build -platform windows/amd64
go run ./tools/winpackage all -stage build/windows-amd64 -version 0.2.0
powershell -NoProfile -ExecutionPolicy Bypass -File packaging/windows/test-install.ps1 `
  -Stage build/windows-amd64
```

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

### Native shell on Windows/Linux (#59)

The per-platform status is in
[the platform support matrix](../ux/platform-support.md). Run on Windows 11 x64
and on Ubuntu 24.04 with both `GDK_BACKEND=x11` and Wayland. Record the OS
build, architecture, desktop session, display scaling, MyGo version and
commands. A cross-build or automated tester run is not this evidence.

1. Fresh launch opens Discover with no country and no audio. Choose a country,
   search, and confirm no autoplay.
2. Start a channel, then return to Home. Confirm Resume is explicit and launch
   never starts playback.
3. Use the keyboard only: Tab/Shift+Tab, arrows, Enter, Esc, `/`, `F`, `M`, `P`,
   `C`, `Space`, and `Ctrl+,`. Confirm the focus ring is visible, pointer hover
   is distinct, and text fields take typing without firing single-key commands.
4. Import an M3U URL and a local file. Check the native file dialog opens above
   the main window, is keyboard usable, and returns focus on cancel. Test a
   path with spaces and non-ASCII characters; on Windows also test a drive path
   and a UNC path.
5. Play a channel and wait three seconds. Watch chrome and the pointer hide;
   moving over the controls or the picture restores both. Pause, mute, drawer,
   quality and Control Center keep chrome visible.
6. Enter PiP and repeat the two-second idle check. Move over the chrome, click
   the picture, and press Space/M. Hidden chrome must return; Close and Return
   must remain reachable.
7. Open Dark, Light and System. Confirm the page and native titlebar agree, with
   no dark first-frame flash in Light. Restart and confirm the stored mode.
8. Resize through 1024×640, 1280×720 and 1470×956; enter fullscreen and leave
   it; minimize, restore and close. Repeat at 100%, 125%, 150% and 200% scaling
   where available.
9. Move the PiP window across displays with different scaling. Confirm it stays
   16:9, inside the work area and at the remembered size. Record Wayland
   placement/always-on-top limitations instead of calling them failures.
10. Force a local library permission failure. The error must name the Mumu data
    folder without exposing the full path, stream URL or credentials.
11. Record screenshots and observations in the release notes; leave this
    section unchecked until each target has a real run.

### Packaging and distribution

- Install the built DMG into `/Applications`, launch it and play a permitted HLS
  channel.
- Run `packaging/qa/sample.sh <pid> 3600 build/qa/soak720` for a soak run and
  repeat at 1080p.
- Fetch the release DMG with `curl`, verify `SHA256SUMS`, attach quarantine with
  `xattr -w com.apple.quarantine 0081` and confirm the Open Anyway flow.
- Confirm a clean second Mac without Homebrew can launch the app.

### Windows x64 packaging

Run on a clean native Windows 10 22H2 and Windows 11 x64 machine, with no Go,
MyGo, MSYS2, npm or manual mpv installation. Record OS build, architecture,
artifact SHA-256, commands and screenshots.

1. Verify `SHA256SUMS`, then run the installer silently and with the directory
   page. Install into a path with spaces and non-ASCII characters. On the CI
   runner, also run `packaging/windows/test-install-script.ps1` against the
   published-shape `install.ps1`; on a real machine, after a Windows release
   exists, test `irm <release>/install.ps1 | iex`.
2. Confirm the Start menu shortcut and Settings > Apps entry. Launch the app:
   the default build opens Watch and can start an authorized stream.
3. Run `Mumu.exe --diagnostics --json <path>`; the report says `storage=ok`,
   `runtime=ok`, `presentation=software`, and `dll-closure` has no missing
   imports.
4. Restart the app and the diagnostics; the local library survives.
5. Import an authorized HLS or MPEG-TS fixture, with explicit private-host
   consent for loopback, and verify video, audible audio, pause, live-edge
   resume, PiP, resize, fullscreen, DPI scaling and shutdown.
6. Rename `libmpv` and `Sqlitecore.dll` one at a time. Diagnostics reports the
   failure and exits 4 or 3; the app does not crash or play audio without a
   picture. Restore both.
7. Reinstall and optionally install a synthetic older version over the app.
   The database hash is unchanged.
8. Uninstall: program files, Start menu shortcut and Settings entry are gone;
   `%APPDATA%\Mumu\mumu.db` and its favorites/recent rows remain.
9. Extract the portable archive to a Unicode path. `data\mumu.db` lives beside
   `Mumu.exe`; the installed `%APPDATA%` database is untouched.
10. Disable the network on the VM and launch again. No native dependency is
    downloaded; the app opens and reports network errors only where it needs
    the network.
11. Observe SmartScreen on the unsigned installer and record the exact prompt.
    Do not disable SmartScreen or Defender.
12. Run as an ordinary non-admin user where the machine allows it.

UTM Windows 11 ARM64 with x64 emulation is supplementary evidence only. It does
not satisfy the native x64 or Windows 10 acceptance.

### Linux x64 packaging

Run on a clean native Ubuntu 22.04, Ubuntu 24.04, Debian 12, Fedora 43 and Arch
Linux x86-64 machine, with no Go, MyGo or manual mpv installation. Record the
distribution, kernel, desktop session (X11 or Wayland), artifact SHA-256 and
commands. Container runs are already automated; this section is the desktop
run they cannot replace.

1. Verify `SHA256SUMS`, install the DEB, RPM or PKGBUILD, and confirm
   `/usr/bin/mumu`, the applications-menu entry and the icon.
2. Launch from the menu. The default build shows the normal startup page and
   refuses Play with an actionable message instead of playing audio only.
3. Run `mumu --diagnostics --json -`; `storage`, `runtime` and `libmpv` are ok,
   `presentation` is `unsupported`, and the runtime detail names
   `/opt/mumu/libmpv/libmpv.so.2`.
4. Repeat on a Wayland session and, where available, an X11 session. Resize,
   fullscreen, move between monitors and check fractional scaling.
5. On a QA machine only, install the `mumu_swpresent` artifact and play an
   authorized HLS/MPEG-TS fixture. Verify video, audible audio through
   PulseAudio and through PipeWire, pause, live-edge resume, PiP, resize,
   fullscreen and shutdown.
6. Install a synthetic older version over the installed one. The desktop entry,
   command and icon still resolve; `$XDG_CONFIG_HOME/Mumu/mumu.db` keeps its
   favorites and recent channels.
7. Remove `libmpv/libmpv.so.2` and `libSqlitecore.so` one at a time.
   Diagnostics reports runtime exit 4 or storage exit 3; the app does not crash
   or play audio without a picture. Restore both.
8. Uninstall with the package manager. `/opt/mumu`, `/usr/bin/mumu` and the
   desktop entry are gone; the user data directory remains.
9. Install the tarball with `install.sh` as a normal user whose home directory
   contains a space and non-ASCII characters. Upgrade it, then run
   `install.sh --uninstall`; the app and links are gone and the library
   remains.
10. Disconnect the network and launch again: no runtime or SQLite module is
    downloaded, and the app opens with honest network errors only where it
    needs the network.

The container matrix in `.github/workflows/linux.yml` pins the image digest it
ran on. Fedora and Arch move forward; a newer image needs a new recorded run.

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

### Software presentation (#56)

This is the production adapter, not a release claim and not a substitute for
the #55 target runs. Windows/amd64 uses it by default. Linux/amd64 still needs
the opt-in tag:

```sh
# Windows PowerShell
go build -o build\mumu.exe ./cmd/mumu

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
- No Windows/Linux GUI run of the production software adapter. Windows/amd64
  uses it by default; Linux/amd64 keeps `mumu_swpresent`.
- The Windows x64 installer/portable candidate has not yet been recorded on a
  clean native Windows 10/11 machine. CI artifacts and UTM x64 emulation are not
  a substitute.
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
- [ ] `windows.yml` dispatch is green on the tagged revision
- [ ] Release dry run (draft tag) has one `SHA256SUMS`, no Linux assets and no
  published-release overwrite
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
- [ ] `mumu-setup-<version>-amd64.exe`
- [ ] `mumu-<version>-windows-amd64-portable.zip`
- [ ] `mumu-libmpv-<version>-windows-amd64.tar.gz`
- [ ] `mumu-libmpv-<version>-windows-amd64-src.tar.gz`
- [ ] `install.ps1`
- [ ] `SHA256SUMS` (one combined file)
- [ ] `latest.json`
- [ ] `THIRD_PARTY_NOTICES.md`

### Windows candidate

- [ ] `go run ./tools/winpackage all -stage build/windows-amd64 -version <version>`
- [ ] `packaging/windows/test-install.ps1 -Stage build/windows-amd64` passes
- [ ] Clean native Windows 11 x64 and Windows 10 22H2 runs are recorded
- [ ] Windows default software GUI, DPI and performance evidence is recorded
  before any playback claim
- [ ] Unsupported Linux builds still refuse Play honestly and never play audio
  only
- [ ] Installer/portable/uninstall preserve `%APPDATA%\Mumu\mumu.db`
- [ ] Spaces and non-ASCII install paths work
- [ ] Missing `libmpv` and `Sqlitecore.dll` produce diagnostics, not a crash
- [ ] No first-launch native dependency download
- [ ] `SHA256SUMS`, notices and LGPL source archive are attached
- [ ] Unsigned/SmartScreen behavior is documented
- [ ] Windows CI artifacts are green, but no release is published before the gate
- [ ] One-line installer passes under PowerShell 5.1 and 7 with a mixed
  `SHA256SUMS`

### Release notes

- [ ] Version and minimum macOS 13.0
- [ ] Apple Silicon only; Intel is not supported in v0.2
- [ ] Unsigned: System Settings > Privacy & Security > Open Anyway
- [ ] SHA-256 verification instructions
- [ ] LGPL runtime source link
- [ ] Known limitation: no VideoToolbox interop in this runtime
- [ ] Known limitation: no notarization
- [ ] Windows candidate is not a published release until the Windows gate passes
