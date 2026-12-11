#!/usr/bin/env bash
# Build, verify and archive the Linux amd64 app.
#
# The authoritative build runs on the Linux CI runner. This script also works
# on macOS when the pinned runtime is already staged or Docker can build it:
#   MUMU_LINUX_RUNTIME=/path/to/runtime/lib make package-linux
#
# MUMU_LINUX_TAGS builds the experimental mumu_swpresent QA variant.
# MUMU_LINUX_OUT changes the MyGo output directory.

set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"

version="${VERSION:-$(sed -n 's/.*"version": "\([^"]*\)".*/\1/p' mygo.json)}"
test -n "$version" || { echo "cannot read version from mygo.json" >&2; exit 1; }
if [[ -n "${VERSION:-}" && "$VERSION" != "$version" ]]; then
  echo "VERSION=$VERSION does not match mygo.json $version" >&2
  exit 1
fi

if [[ -n "${MUMU_LINUX_TAGS:-}" && "${GOFLAGS:-}" == *"-tags"* ]]; then
  echo "GOFLAGS already sets -tags; build without MUMU_LINUX_TAGS or unset GOFLAGS" >&2
  exit 1
fi

out="${MUMU_LINUX_OUT:-build}"
stage="$out/linux-amd64"
slug="mumu"
runtime="${MUMU_LINUX_RUNTIME:-build/linux-runtime/lib}"

if [[ ! -f "$runtime/libmpv.so.2" ]]; then
  echo "building pinned runtime first"
  bash "$root/packaging/linux/build-lgpl-runtime.sh"
  runtime="build/linux-runtime/lib"
fi

bash "$root/packaging/linux/prepare-runtime.sh" "$runtime"

if [[ -n "${MUMU_LINUX_TAGS:-}" ]]; then
  export GOFLAGS="${GOFLAGS:-} -tags=${MUMU_LINUX_TAGS}"
fi

go tool mygo build -platform linux/amd64 -o "$out"

for file in "$slug" "$slug.desktop" "$slug.png" "PKGBUILD" "install.sh"; do
  if [[ ! -f "$stage/$file" ]]; then
    echo "mygo build did not produce $stage/$file" >&2
    exit 1
  fi
done
if ! compgen -G "$stage/${slug}_*_amd64.deb" >/dev/null; then
  echo "mygo build did not produce a Debian package in $stage" >&2
  exit 1
fi
if ! compgen -G "$stage/${slug}-*.x86_64.rpm" >/dev/null; then
  echo "mygo build did not produce an RPM package in $stage" >&2
  exit 1
fi
if [[ ! -f "$stage/${slug}-${version}-linux-amd64.tar.gz" ]]; then
  echo "mygo build did not produce the Linux archive in $stage" >&2
  exit 1
fi

runtime_archive="$stage/mumu-libmpv-${version}-linux-amd64.tar.gz"
(cd "$runtime" && tar -czf "$root/$runtime_archive" .)

extra="$(basename "$runtime_archive")"
if [[ -z "${MUMU_LINUX_TAGS:-}" ]]; then
  bash "$root/packaging/linux/collect-sources.sh" "$version" "$stage"
  source_archive="$stage/mumu-libmpv-${version}-linux-amd64-src.tar.gz"
  extra="$extra,$(basename "$source_archive")"
fi

go run ./tools/linpackage all \
  -stage "$stage" \
  -version "$version" \
  -config mygo.json \
  -extra "$extra"

echo "Linux artifacts in $stage"
