#!/usr/bin/env bash
# Collect the exact sources and build recipe of the bundled Linux runtime.
#
# LGPL requires the corresponding source next to the binaries. The archives are
# pinned in packaging/macos/mpv-runtime.json, verified, and packed with the
# Linux build scripts, licenses and the patched Go binding.
#
# Usage: packaging/linux/collect-sources.sh <version> <outdir>

set -euo pipefail

version="${1:?usage: collect-sources.sh <version> <outdir>}"
outdir="${2:?usage: collect-sources.sh <version> <outdir>}"

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
manifest="$root/packaging/macos/mpv-runtime.json"
work="${MUMU_SOURCE_WORK:-${TMPDIR:-/tmp}/mumu-linux-runtime-sources}"
mkdir -p "$work" "$outdir"

python="$(command -v python3 || command -v python || true)"
test -n "$python" || { echo "python3 is required" >&2; exit 1; }

while IFS=$'\t' read -r name url sha; do
  sha="${sha%$'\r'}"
  archive="$work/$(basename "$url")"
  if [[ ! -f "$archive" ]]; then
    echo "fetching $name"
    curl -fL --retry 3 --retry-delay 2 --max-time 900 -o "$archive" "$url"
  fi
  "$python" - "$archive" "$sha" <<'PY'
import hashlib, sys
digest = hashlib.sha256()
with open(sys.argv[1], 'rb') as source:
    for chunk in iter(lambda: source.read(1024 * 1024), b''):
        digest.update(chunk)
if digest.hexdigest() != sys.argv[2]:
    raise SystemExit('source checksum mismatch: ' + digest.hexdigest())
PY
done < <("$python" - "$manifest" <<'PY'
import json, sys
with open(sys.argv[1], encoding='utf-8') as source:
    data = json.load(source)
items = [dict(data['libmpv'], name='mpv')] + data['components'] + data['build_only']
for item in items:
    if item.get('source', '').startswith(('http://', 'https://')) and item.get('sha256'):
        print(item['name'], item['source'], item['sha256'], sep='\t')
PY
)

stage="$work/bundle"
rm -rf "$stage"
mkdir -p "$stage/sources" "$stage/build"
cp "$work"/*.tar.gz "$work"/*.tar.xz "$stage/sources/" 2>/dev/null || true
cp -R "$root/packaging/linux" "$stage/build/linux"
rm -rf "$stage/build/linux/__pycache__"
cp -R "$root/packaging/macos/licenses" "$stage/build/licenses"
cp "$root/packaging/macos/mpv-runtime.json" "$stage/build/mpv-runtime.json"
cp "$root/go.mod" "$root/go.sum" "$stage/"
cp "$root/THIRD_PARTY_NOTICES.md" "$stage/"
cp -R "$root/third_party/go-mpv" "$stage/"
cp "$root/docs/architecture/playback.md" "$stage/"

tar -czf "$outdir/mumu-libmpv-${version}-linux-amd64-src.tar.gz" -C "$stage" .

echo "collected Linux runtime sources in $outdir"
