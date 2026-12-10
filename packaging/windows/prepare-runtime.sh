#!/usr/bin/env bash
# Stage the pinned Windows libmpv runtime where MyGo copies app resources.
#
# build/windows-runtime/lib  ->  resources/windows-amd64/libmpv
#
# Usage:
#   packaging/windows/prepare-runtime.sh [runtime-dir]
#
# MUMU_WINDOWS_RUNTIME can name a runtime directory instead of the argument.

set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
source_dir="${1:-${MUMU_WINDOWS_RUNTIME:-$root/build/windows-runtime/lib}}"
dest="$root/resources/windows-amd64/libmpv"

if [[ ! -f "$source_dir/libmpv-2.dll" ]]; then
  echo "missing runtime: $source_dir/libmpv-2.dll" >&2
  echo "build it with packaging/windows/build-lgpl-runtime.sh, or set MUMU_WINDOWS_RUNTIME" >&2
  exit 1
fi
if [[ ! -f "$source_dir/runtime.json" ]]; then
  echo "missing runtime manifest: $source_dir/runtime.json" >&2
  exit 1
fi

rm -rf "$dest"
mkdir -p "$dest"
cp "$source_dir/"*.dll "$dest/"
cp "$source_dir/runtime.json" "$dest/"

count="$(find "$dest" -maxdepth 1 -type f -name '*.dll' | wc -l | tr -d ' ')"
if [[ "$count" -lt 2 ]]; then
  echo "runtime holds $count DLLs, want at least 2" >&2
  exit 1
fi

echo "staged $count DLLs in $dest"
