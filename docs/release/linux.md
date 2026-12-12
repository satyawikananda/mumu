# Linux packaging

Status: **candidate**. The Linux amd64 stage builds, verifies and installs in
clean containers; the first CI matrix is recorded in
[validation](../architecture/validation.md#linux-packaging-58). No desktop
X11/Wayland run is recorded yet and no Linux artifact is published. Default
builds still refuse Play until the software presentation path is promoted and
its Ubuntu 24.04 evidence is recorded (#56). The `mumu_swpresent` variant exists
only for that QA work.

Ubuntu 22.04 LTS, Ubuntu 24.04 LTS, Debian 12, Fedora 43 and current Arch
Linux on x86-64 are the candidate matrix. The release claim is made only after
a clean install, launch and playback run on each stated distribution and on both
X11 and Wayland where the desktop offers them. ARM64, Flatpak and AppImage are
out of scope. A distribution that satisfies the glibc, GTK 3 and audio
requirements may work, but it is not claimed until it is tested.

## What ships

MyGo 0.9 makes the stage in `build/linux-amd64/`:

```text
mumu                                  MyGo native UI application
libSqlitecore.so                      MyGo 0.9 SQLite native module
libmpv/                               pinned LGPL runtime, flat SONAME files
  libmpv.so.2
  libavcodec.so.62
  ...
  runtime.json                        hashes, features and glibc baseline
licenses/                             third-party license texts
LICENSE                               mumu's MIT license
THIRD_PARTY_NOTICES.md
icon.png
mumu.png                              desktop icon
mumu.desktop                          desktop entry
mumu_<version>_amd64.deb
mumu-<version>-1.x86_64.rpm
mumu-<version>-linux-amd64.tar.gz     archive installed by install.sh
mumu-256x256.png                      icons the PKGBUILD installs
mumu-512x512.png
PKGBUILD
install.sh                            per-user installer and uninstaller
.mygo-files                           MyGo update bookkeeping
linux-artifact.json                   machine-readable verification report
SHA256SUMS
mumu-libmpv-<version>-linux-amd64.tar.gz
mumu-libmpv-<version>-linux-amd64-src.tar.gz
```

The Debian, RPM and Arch packages install the app in `/opt/mumu`, link
`/usr/bin/mumu`, and register the desktop entry, icons and MIME types. The
tarball's `install.sh` installs the same app for one user in
`~/.local/mumu.app` and links `~/.local/bin/mumu`.

Every bundled library is a regular file named after its SONAME. The build
dereferences meson's symbol links before packaging, so no archive, package or
install script has to preserve them.

## Supported matrix

| Distribution | Package | Notes |
| --- | --- | --- |
| Ubuntu 22.04 LTS | DEB | Container matrix row; glibc 2.35 baseline, GTK 3.24 |
| Ubuntu 24.04 LTS | DEB | Container matrix row; `libasound2t64` and `libssl3t64` are listed first |
| Debian 12 | DEB | Container matrix row; glibc 2.36 |
| Fedora 43 | RPM | Container matrix row; GTK 3, PipeWire desktops use `pipewire-pulse`/`pipewire-alsa` |
| Arch Linux | PKGBUILD | Container matrix row at the recorded image digest; package built with `makepkg` |

On Ubuntu 24.04 the DEB must prefer `libasound2t64` over `libasound2`:
`liboss4-salsa-asound2` also provides `libasound2`, and selecting it installs an
OSS4 stub without `snd_pcm_get_chmap@ALSA_0.9`.

The runtime requires glibc 2.35 or later, GTK 3, the ALSA and PulseAudio
client libraries (mpv chooses the output), OpenSSL 3 and fontconfig. x86-64
only. Wayland sessions use GTK's Wayland backend; libmpv itself has no X11 or
Wayland dependency because video is presented through the software bitmap path.

The container matrix pins the image digest it ran on. Fedora and Arch move
forward; a newer image needs a new recorded run, not a silent version claim.

## Runtime pins

The Linux runtime is built from the same pinned sources as the macOS and
Windows runtimes. `packaging/macos/mpv-runtime.json` is the source-pin record;
the Linux flags live in `packaging/linux/build-lgpl-runtime.sh`.

| Component | Version | License | Linux note |
| --- | --- | --- | --- |
| libmpv | 0.42.0 | LGPL-2.1-or-later | libmpv only, `-Dgpl=false` |
| FFmpeg | 9.0.2 | LGPL-2.1-or-later | OpenSSL TLS, no GPL or version3 |
| libplacebo | 7.387.0 | LGPL-2.1-or-later | software path, no Vulkan/OpenGL |
| libass | 0.17.5 | ISC | fontconfig provider |
| FreeType | 2.13.3 | FTL or GPL-2.0-or-later | no zlib/PNG/Brotli |
| FriBidi | 1.0.16 | LGPL-2.1-or-later | |
| HarfBuzz | 15.1.0 | MIT | no ICU/GLib |

The build records `tls=openssl`, `subtitles=fontconfig`, `audio=alsa,pulse`,
`video=software`, `gpl=false`, the glibc baseline and the maximum
GLIBCXX/CXXABI requirements in `libmpv/runtime.json`. `tools/linpackage` fails
when the manifest, file hashes, SONAMEs, `$ORIGIN` runpaths or symbol versions
do not match.

System libraries the bundle links: `libasound.so.2`, `libpulse.so.0`,
`libssl.so.3`, `libcrypto.so.3`, `libfontconfig.so.1`, `libstdc++.so.6`,
`libgcc_s.so.1` and `libz.so.1`, with glibc and the dynamic loader. `mygo.json`
declares the matching packages for DEB, RPM and Arch, and the verifier proves
that declaration matches the actual ELF closure.

## Build

The authoritative build runs on the Linux CI runner
(`.github/workflows/linux.yml`). It builds the runtime in the pinned Ubuntu
22.04 container, packages the default and `mumu_swpresent` stages, verifies
them and installs each package in a clean container.

### Any machine with Docker

```sh
make linux-runtime        # pinned Ubuntu 22.04 builder, glibc 2.35
make package-linux
```

`packaging/linux/build-lgpl-runtime.sh` pulls the image by digest from
`packaging/linux/builder.json`, mounts the repository, and runs the same script
inside the container. On a machine without Docker the runtime cannot be built;
stage a `build/linux-runtime/lib` directory from CI or another Linux host.

### Linux x86-64 host

```sh
packaging/linux/build-lgpl-runtime.sh
make package-linux
```

The script installs the pinned build packages with `apt-get` when it runs as
root. A host that is not Ubuntu 22.04 declares a different glibc baseline; set
`MUMU_LINUX_RUNTIME_ALLOW_HOST=1` only to record that explicitly.

### Direct commands

```sh
bash packaging/linux/prepare-runtime.sh
go tool mygo build -platform linux/amd64
go run ./tools/linpackage all -stage build/linux-amd64 -version 0.1.0
bash packaging/linux/test-install.sh deb build/linux-amd64
```

`linpackage` checks:

- the executable and SQLite module are x86-64 ELF images, and the executable is
  0755;
- `libmpv.so.2` exists and every manifest hash matches the file on disk;
- every bundled library's SONAME equals its file name and its runpath contains
  `$ORIGIN`;
- every DT_NEEDED resolves to a bundled file or a declared system library;
- no shipped file needs a newer glibc than the runtime baseline;
- the desktop entry, icon, install script, notices and licenses are present;
- the DEB, RPM, tarball, PKGBUILD and Arch icons exist;
- no HTML, JavaScript, CSS, static library or debug file ships;
- `mygo.json` sets `linux.webview` to `false` and declares every system package.

The `mumu_swpresent` QA variant:

```sh
make package-linux-sw
```

It is written to `build/swpresent/linux-amd64/` and is never a release
artifact.

## Install and data

### Debian, Ubuntu

```sh
sudo apt install ./mumu_0.1.0_amd64.deb
sudo apt remove mumu
```

### Fedora

```sh
sudo dnf install ./mumu-0.1.0-1.x86_64.rpm
sudo dnf remove mumu
```

### Arch Linux

```sh
cd build/linux-amd64
makepkg -si
sudo pacman -R mumu
```

Copy `PKGBUILD`, the archive and both `mumu-256x256.png` and `mumu-512x512.png`
files from a release into one directory before running `makepkg`.

### Per-user installer

```sh
sh install.sh        # installs into ~/.local/mumu.app and ~/.local/bin
sh install.sh --uninstall
```

`install.sh` refuses to run as root. It installs the archive next to the script,
or the archive it is given. It registers the desktop entry and icon under
`${XDG_DATA_HOME:-$HOME/.local/share}`, keeps existing data, and removes only the
app, its desktop entry and its links on uninstall.

### User data

The app keeps its library and logs in the per-user configuration directory:

```text
${XDG_CONFIG_HOME:-$HOME/.config}/Mumu/mumu.db
${XDG_CONFIG_HOME:-$HOME/.config}/Mumu/logs/mumu.log
${XDG_CACHE_HOME:-$HOME/.cache}/Mumu
```

All four install paths preserve that directory on upgrade and uninstall. The
application does not use `XDG_DATA_HOME` for its database; MyGo resolves user
data through `os.UserConfigDir`. A future change to that layout needs a
migration, not a silent move.

## Diagnostics

```sh
mumu --diagnostics --json -
mumu --diagnostics --json /tmp/diagnostics.json
```

The report covers the app version, executable and resource paths, the SQLite
module, the bundled libmpv manifest, the runtime load and client API, storage
and the presentation mode. On Linux and Windows the manifest check verifies the
size and SHA-256 of every runtime file, not just the file's presence.
`unsupported` in the default build is a warning: Play refuses instead of playing
audio without a picture. Exit codes match the macOS and Windows builds: 0
healthy, 2 a required resource, 3 storage, 4 the media runtime.

The report records local paths. Review it before sharing.

## Verification

Automated in CI:

```sh
bash packaging/linux/build-lgpl-runtime.sh
bash packaging/linux/package.sh
go run ./tools/linpackage all -stage build/linux-amd64 -version 0.1.0
MUMU_MPV_LIBRARY=$PWD/build/linux-runtime/lib \
MUMU_MPV_INCLUDE=$PWD/build/linux-runtime/include \
  bash packaging/qa/test-headless.sh
bash packaging/linux/test-install.sh deb build/linux-amd64 build-prev/linux-amd64
```

`test-install.sh` runs one clean container per matrix row. It installs a
synthetic previous version, checks the package's dependency metadata and that
WebKitGTK is absent, checks `--diagnostics`, desktop files, icons and the runtime
path, upgrades, disconnects the container network and checks the installed app
again, then uninstalls and proves the data directory survives. The tarball row
runs `install.sh` as a normal user whose home directory contains a space and
non-ASCII characters.

Container results are not GUI proof. Manual desktop QA is still required for a
release claim:

- clean Ubuntu 24.04, Debian 12, Fedora 43 and Arch installs;
- launch from the applications menu on X11 and Wayland sessions; the default
  build shows its normal pages and refuses Play instead of playing audio only;
- authorized HLS/MPEG-TS fixture with audio through the `mumu_swpresent`
  variant;
- pause, live-edge resume, PiP transfer, resize, fullscreen and shutdown;
- upgrade and uninstall preserve the library;
- a home directory with spaces or non-ASCII characters;
- missing runtime and missing SQLite module produce actionable errors.

### Verifying downloads

`SHA256SUMS` lists the release files in `sha256sum -c` format:

```sh
sha256sum -c SHA256SUMS
```

It catches a download that is broken or cut short; it does not authenticate the
publisher. The Linux candidates are not signed, and the distribution packages
are unsigned unless a distribution rebuilds them.

## LGPL

The runtime is dynamically linked and unmodified. Users may replace it with a
compatible build by setting `MUMU_MPV_LIBRARY` to a file or a colon-separated
list of directories, or by replacing `libmpv/` beside the executable. The
loader searches `libmpv/`, then the executable's directory, then the dynamic
loader's own path.

Every release publishes the corresponding source, build script and flags as
`mumu-libmpv-<version>-linux-amd64-src.tar.gz`. License texts are in
`licenses/`. See [THIRD_PARTY_NOTICES.md](../../THIRD_PARTY_NOTICES.md).

## Known limitations

- Default builds refuse Play; `mumu_swpresent` is QA-only until #56 records the
  Ubuntu 24.04 run and the tag is promoted for Linux.
- No GPU decoding; the software path sets `hwdec=no`.
- A 1080p60 source does not reach 60 fps on the tested Mac hardware; expect the
  same CPU limit on Linux.
- No PipeWire-native audio output; PipeWire desktops use `pipewire-pulse` or
  `pipewire-alsa`.
- No auto-update configuration, code signing or distro repository submission.
- Fedora and Arch images are rolling; the recorded digest is the evidence, not
  the tag.
- ARM64, Flatpak, AppImage, Snap and musl distributions are out of scope.
