# Release

- [macOS packaging](macos.md): requirements, runtime build, bundle verification,
  release assets and unsigned distribution.
- [Windows packaging](windows.md): x64 candidate installer, portable archive,
  pinned libmpv runtime, packaging gate and unsigned distribution.
- [Linux packaging](linux.md): x64 candidate DEB, RPM, tarball, PKGBUILD, pinned
  libmpv runtime, dependency closure and container install checks.
- [Testing](testing.md): automated checks, manual QA matrix and the release
  checklist.

Published release artifacts are arm64 macOS only. The app is ad-hoc signed and
not notarized. Verify the published SHA-256 and follow the Gatekeeper steps in
the packaging guide. The Windows x64 installer and portable archive are
candidates; they are not published until the Windows playback and QA gates pass.
The Linux x64 packages are candidates; they are not published until the
Linux presentation and desktop QA gates pass.
