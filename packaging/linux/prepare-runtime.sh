#!/usr/bin/env bash
# Stage the pinned Linux libmpv runtime where MyGo copies app resources.
#
# build/linux-runtime/lib  ->  resources/linux-amd64/libmpv
#
# Usage:
#   packaging/linux/prepare-runtime.sh [runtime-dir]
#
# MUMU_LINUX_RUNTIME can name a runtime directory instead of the argument.

set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
source_dir="${1:-${MUMU_LINUX_RUNTIME:-$root/build/linux-runtime/lib}}"
dest="$root/resources/linux-amd64/libmpv"

if [[ ! -f "$source_dir/libmpv.so.2" ]]; then
  echo "missing runtime: $source_dir/libmpv.so.2" >&2
  echo "build it with packaging/linux/build-lgpl-runtime.sh, or set MUMU_LINUX_RUNTIME" >&2
  exit 1
fi
if [[ ! -f "$source_dir/runtime.json" ]]; then
  echo "missing runtime manifest: $source_dir/runtime.json" >&2
  exit 1
fi

rm -rf "$dest"
mkdir -p "$dest"
cp "$source_dir/"*.so* "$dest/"
cp "$source_dir/runtime.json" "$dest/"

if find "$dest" -type l | grep -q .; then
  echo "runtime staging kept a symbolic link; the package needs resolved files" >&2
  find "$dest" -type l >&2
  exit 1
fi

count="$(find "$dest" -maxdepth 1 -type f -name '*.so*' | wc -l | tr -d ' ')"
if [[ "$count" -lt 2 ]]; then
  echo "runtime holds $count libraries, want at least 2" >&2
  exit 1
fi

echo "staged $count libraries in $dest"
