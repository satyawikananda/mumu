#!/usr/bin/env bash
# Build, verify and archive the Windows amd64 app.
#
# The authoritative build runs on the Windows CI runner. This script also works
# on macOS or Linux when a pinned runtime is already staged:
#   MUMU_WINDOWS_RUNTIME=/path/to/runtime/lib make package-windows
#
# MUMU_WINDOWS_TAGS builds the experimental mumu_swpresent QA variant.
# MUMU_WINDOWS_OUT changes the MyGo output directory.

set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"

version="${VERSION:-$(sed -n 's/.*"version": "\([^"]*\)".*/\1/p' mygo.json)}"
test -n "$version" || { echo "cannot read version from mygo.json" >&2; exit 1; }

out="${MUMU_WINDOWS_OUT:-build}"
stage="$out/windows-amd64"
runtime="${MUMU_WINDOWS_RUNTIME:-build/windows-runtime/lib}"

if [[ ! -f "$runtime/libmpv-2.dll" ]]; then
  case "$(uname -s)" in
    MINGW*|MSYS*)
      echo "building pinned runtime first"
      bash "$root/packaging/windows/build-lgpl-runtime.sh"
      runtime="build/windows-runtime/lib"
      ;;
    *)
      echo "missing Windows runtime: $runtime/libmpv-2.dll" >&2
      echo "set MUMU_WINDOWS_RUNTIME to a staged pinned runtime, or build it in MSYS2" >&2
      exit 1
      ;;
  esac
fi

case "$(uname -s)" in
  MINGW*|MSYS*|Windows_NT) ;;
  *)
    command -v makensis >/dev/null || {
      echo "missing makensis: install NSIS 3.13 (brew install makensis)" >&2
      exit 1
    }
    ;;
esac

bash "$root/packaging/windows/prepare-runtime.sh" "$runtime"

if [[ -n "${MUMU_WINDOWS_TAGS:-}" ]]; then
  export GOFLAGS="${GOFLAGS:-} -tags=${MUMU_WINDOWS_TAGS}"
fi

go tool mygo build -platform windows/amd64 -o "$out"

installer="$stage/mumu-setup-${version}-amd64.exe"
if [[ ! -f "$installer" ]]; then
  echo "mygo build did not produce $installer" >&2
  echo "install NSIS or use -skip-installer only for a portable-only test" >&2
  exit 1
fi

runtime_archive="$stage/mumu-libmpv-${version}-windows-amd64.tar.gz"
(cd "$runtime" && tar -czf "$root/$runtime_archive" .)

bash "$root/packaging/windows/collect-sources.sh" "$version" "$stage"
source_archive="$stage/mumu-libmpv-${version}-windows-amd64-src.tar.gz"

cp "$root/packaging/windows/install.ps1" "$stage/install.ps1"

extra="$(basename "$runtime_archive"),$(basename "$source_archive")"
go run ./tools/winpackage all \
  -stage "$stage" \
  -version "$version" \
  -extra "$extra"

echo "Windows artifacts in $stage"
