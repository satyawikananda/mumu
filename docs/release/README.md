# Release

- [macOS packaging](macos.md): requirements, runtime build, bundle verification,
  release assets and unsigned distribution.
- [Windows packaging](windows.md): x64 candidate installer, portable archive,
  pinned libmpv runtime, packaging gate and unsigned distribution.
- [Linux packaging](linux.md): x64 candidate DEB, RPM, tarball, PKGBUILD, pinned
  libmpv runtime, dependency closure and container install checks.
- [Testing](testing.md): automated checks, manual QA matrix and the release
  checklist.

The release workflow stages arm64 macOS and Windows amd64 assets in one draft.
The macOS app is ad-hoc signed and not notarized; Windows artifacts are unsigned.
Verify the published `SHA256SUMS` and follow the Gatekeeper or SmartScreen steps
in the packaging guides. The Windows x64 installer and portable archive stay
draft-only until the Windows playback and QA gates pass. The Linux x64 packages
are candidates; they are not published until the Linux presentation and desktop
QA gates pass, and the v0.2.0 matrix excludes them.
