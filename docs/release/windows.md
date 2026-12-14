# Windows packaging

Status: **candidate**. The Windows x64 stage builds and passes the local PE and
import-closure verifier, but clean-machine installation, launch and playback
are still pending. It is not a published release. Windows/amd64 default builds
now use the software presentation path; the Windows GUI and performance
evidence (#56) is still required before a release claim.

Windows 10 22H2 and Windows 11 x64 are the candidate baseline. The release claim
is made only after a clean native x64 run on each stated version. ARM64 Windows
is out of scope.

## What ships

MyGo 0.9 makes the stage in `build/windows-amd64/`:

```text
Mumu.exe                      MyGo native UI application
Sqlitecore.dll                MyGo 0.9 SQLite native module
libmpv/                       pinned LGPL runtime, flat DLL closure
  libmpv-2.dll
  libavcodec-*.dll
  ...
  runtime.json                hashes and feature record
licenses/                     third-party license texts
LICENSE                       mumu's MIT license
THIRD_PARTY_NOTICES.md
icon.png
.mygo-files                   MyGo update bookkeeping
install.ps1                   one-line installer asset (candidate)
mumu-setup-<version>-amd64.exe
mumu-<version>-windows-amd64-portable.zip
mumu-libmpv-<version>-windows-amd64.tar.gz
mumu-libmpv-<version>-windows-amd64-src.tar.gz
windows-artifact.json
SHA256SUMS
```

The installer and portable archive carry the same app. The portable archive
adds a `portable` marker and wraps everything in `Mumu/`; it does not include
the installer or `.mygo-files`.

## Runtime pins

The Windows runtime is built from the same pinned sources as the macOS runtime.
`packaging/macos/mpv-runtime.json` is the source-pin record; the Windows flags
live in `packaging/windows/build-lgpl-runtime.sh`.

| Component | Version | License | Windows note |
| --- | --- | --- | --- |
| libmpv | 0.42.0 | LGPL-2.1-or-later | libmpv only, `-Dgpl=false` |
| FFmpeg | 9.0.2 | LGPL-2.1-or-later | SChannel TLS, native threads |
| libplacebo | 7.387.0 | LGPL-2.1-or-later | software path, no Vulkan/OpenGL/D3D11 |
| libass | 0.17.5 | ISC | DirectWrite font provider |
| FreeType | 2.13.3 | FTL or GPL-2.0-or-later | no zlib/PNG/Brotli |
| FriBidi | 1.0.16 | LGPL-2.1-or-later | |
| HarfBuzz | 15.1.0 | MIT | no ICU/GLib |

The build records `tls=schannel`, `subtitles=directwrite`, `audio=wasapi` and
`gpl=false` in `libmpv/runtime.json`. `tools/winpackage` fails when the runtime
manifest, DLL hashes or feature record do not match. MinGW runtime DLLs that the
PE closure requires ship with their GCC and mingw-w64 license texts under
`licenses/`.

No DLL is downloaded at first launch. `mygo build` places `Sqlitecore.dll` and
the runtime in the stage, and the packaged app loads them from its own folder.

## Build

The authoritative build runs on the Windows CI runner
(`.github/workflows/windows.yml`). It builds the runtime in MSYS2 UCRT64, then
builds, verifies and smoke-tests the app.

### macOS or Linux

Cross-compiling the app is supported. The runtime must already be staged; it
cannot be built without an MSYS2 UCRT64 toolchain.

```sh
brew install makensis
MUMU_WINDOWS_RUNTIME=/path/to/windows-runtime/lib make package-windows
```

NSIS 3.13 is the pinned installer compiler. On Windows, `mygo build` uses an
installed NSIS or downloads the pinned copy.

### Windows MSYS2 UCRT64

```sh
packaging/windows/build-lgpl-runtime.sh
make package-windows
```

`make windows-runtime` builds only the runtime. `make package-windows` builds
and verifies the app. The default stage carries the software presentation path;
there is no separate Windows QA tag.

### Direct Go commands

```sh
go tool mygo build -platform windows/amd64
go run ./tools/winpackage all -stage build/windows-amd64 -version 0.2.0
```

`winpackage` checks:

- `Mumu.exe` is amd64 GUI; `Sqlitecore.dll` and every runtime DLL are amd64;
- the NSIS installer is a valid PE (its 32-bit stub is expected);
- every non-system import resolves beside the importer;
- `libmpv/runtime.json` matches every runtime DLL;
- notices, licenses and the icon are present;
- no HTML/JS/CSS, build library, debug symbol, certificate or log file ships;
- the installer, portable archive and runtime/source archives have SHA-256 sums.

## One-line install

The candidate stage carries `install.ps1`, the asset for:

```powershell
irm https://github.com/satyawikananda/mumu/releases/latest/download/install.ps1 | iex
```

The script fetches `SHA256SUMS` and the latest Windows amd64 installer from the
same release, verifies the installer's SHA-256, runs it silently for the current
user, and opens the installed app. It accepts `MUMU_INSTALL_URL` for a local test
directory and `MUMU_NO_OPEN=1` to leave the app closed.

This one-liner is **candidate only** until a Windows release is published with
`install.ps1`, `SHA256SUMS` and `mumu-setup-<version>-amd64.exe`. The repository
still has no Windows release.

## Installer

MyGo's per-user installer needs no administrator rights:

```text
%LOCALAPPDATA%\Programs\Mumu
```

It adds a Start menu shortcut, an uninstaller in Settings > Apps, and offers a
desktop shortcut on the finish page. Silent installs (`/S`) create no desktop
shortcut. A custom folder is chosen on the directory page or with `/D=`:

```powershell
Start-Process .\mumu-setup-0.2.0-amd64.exe `
  -ArgumentList '/S /D=C:\Users\Jöhn\Programs with spaces\Mumu' -Wait
```

`/D=` must be the last argument and must not be quoted, even when the path
contains spaces. `Start-Process` passes the string raw; quoting it would become
part of the path. NSIS runs Unicode, so non-ASCII folders work.

An installed version keeps its folder when a newer installer runs. The
uninstaller removes the installed program, its shortcuts and its Settings > Apps
entry. It does not remove user data.

### User data

The app keeps its library in the per-user data directory:

```text
%APPDATA%\Mumu\mumu.db
%APPDATA%\Mumu\logs\mumu.log
```

Upgrade and uninstall preserve that directory. The installer does not remove
files an older version left in its own folder; a future release may add cleanup.

### Portable archive

Extract the ZIP and run `Mumu\Mumu.exe`. The `portable` marker next to the
executable makes the app keep data beside itself:

```text
Mumu\
  Mumu.exe
  portable
  data\
    mumu.db
    cache\
    logs\
```

The installed app has no marker, so it always uses `%APPDATA%\Mumu`. A portable
copy in a read-only folder fails with an actionable message instead of writing
somewhere else. Do not add the marker to an installed copy if the data must
survive an uninstall.

## Diagnostics

```powershell
Mumu.exe --diagnostics --json C:\path\diagnostics.json
Mumu.exe --diagnostics --json -
```

Without `--json`, the report is written to `%APPDATA%\Mumu\logs\diagnostics.json`
(or `data\logs\diagnostics.json` in portable mode). The report covers:

- app version, OS build, architecture and paths;
- amd64 PE headers for the app, SQLite module and runtime DLLs;
- the non-system DLL closure;
- `libmpv/runtime.json` verifies every runtime DLL's size and SHA-256;
- storage open/close;
- runtime load and client API;
- presentation mode (`software` in the default build; `unsupported` on other
  targets without a presentation path).

Exit codes:

| Code | Meaning |
| --- | --- |
| 0 | startable; unsupported presentation is a warning |
| 2 | a required resource or PE check failed |
| 3 | the local library could not be opened |
| 4 | the media runtime could not be loaded |

The app writes `%APPDATA%\Mumu\logs\mumu.log` on every launch, capped at 4 MiB
with one `.1` backup. Logs do not include environment dumps, tokens or full
stream URLs. Review a report before sharing it; it contains local paths.

## Unsigned distribution and SmartScreen

Release candidates are unsigned. Windows SmartScreen warns on first launch:

```text
Windows protected your PC
More info > Run anyway
```

Do not disable SmartScreen, Defender or any OS security feature. The published
SHA-256 sums catch a broken download; they do not authenticate the publisher.
A signed build requires a maintainer certificate:

```json
{
  "windows": {
    "certificate": "certs/code-signing.pfx"
  }
}
```

The password comes from `MYGO_WINDOWS_CERTIFICATE_PASSWORD`; alternatively
`windows.signCommand` names a signing command with `%1` for the file. Neither
secret belongs in the repository, and this project's CI has no signing secret.

## Verification

Automated on Windows CI:

```powershell
go tool mygo build -platform windows/amd64
go run ./tools/winpackage all -stage build/windows-amd64 -version 0.2.0
go test ./internal/diagnostics ./internal/winpe ./internal/winpackage
powershell -NoProfile -ExecutionPolicy Bypass -File packaging/windows/test-install.ps1 `
  -Stage build/windows-amd64
```

`test-install.ps1` checks a silent install into a path with spaces and Unicode,
diagnostics, database creation and preservation, reinstall, optional
installer-over-installer upgrade, missing runtime and missing SQLite errors,
uninstall with data preservation, and the portable layout.
`test-install-script.ps1` serves a mixed-platform `SHA256SUMS` and runs the
downloaded one-liner under Windows PowerShell 5.1 and PowerShell 7; both must
select the Windows amd64 installer and verify its SHA-256.

Manual clean-machine QA is still required for a release claim:

- no Go, MyGo, MSYS2, npm or manual mpv installation;
- offline launch, no first-launch native download;
- default build plays an authorized HLS/MPEG-TS fixture with audio, or reports a
  missing runtime honestly;
- pause, live-edge resume, PiP, resize, fullscreen and shutdown;
- SmartScreen observation, standard user, spaces/non-ASCII paths;
- upgrade and uninstall preserve the library.

UTM Windows 11 ARM64 with x64 emulation is supplementary evidence only. It is
not a native x64 or performance result.

## LGPL

The runtime is dynamically linked and unmodified. Users may replace it with a
compatible build by putting the DLLs in `Mumu\libmpv` or by setting
`MUMU_MPV_LIBRARY` to an absolute DLL or directory list. The Windows loader
never searches the working directory or `PATH`; it uses
`LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR | LOAD_LIBRARY_SEARCH_SYSTEM32`.

Every release publishes the corresponding source, build script and flags as
`mumu-libmpv-<version>-windows-amd64-src.tar.gz`. The license texts are in
`licenses/`. See [THIRD_PARTY_NOTICES.md](../../THIRD_PARTY_NOTICES.md).

## Known limitations

- Windows 10 22H2 remains unverified until a clean machine run is recorded.
- Default Windows builds use the software presentation path; #56 GUI and
  performance evidence is still required before a release claim.
- No hardware decoding; the software path uses `hwdec=no`.
- No code signing.
- Installer upgrades do not remove obsolete files from the install folder.
- The installer is per-user only; there is no all-users install.
- The NSIS installer is a 32-bit stub; the app and DLLs are x64.
- Reproducibility is a pinned recipe plus checksums, not bit-for-bit identity
  across MSYS2 or NSIS builds.
