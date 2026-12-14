#!/usr/bin/env bash
# Build the pinned LGPL libmpv runtime for Windows amd64.
#
# Run inside an MSYS2 UCRT64 shell on Windows. The source pins live in
# packaging/macos/mpv-runtime.json; this script owns the Windows build flags.
# It is a maintainer and CI command, never a user requirement.
#
# Output:
#   build/windows-runtime/lib        flat DLL closure plus runtime.json
#   build/windows-runtime/include    mpv headers for the ABI probe
#
# Requirements: MSYS2 UCRT64, gcc, g++, make, meson, ninja, cmake, pkg-config,
# python, curl, tar, xz, objdump.

set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
manifest="$root/packaging/macos/mpv-runtime.json"
work="${MUMU_WINDOWS_RUNTIME_WORK:-$(mktemp -d)}"
prefix="$work/prefix"
src="$work/src"
out="$root/build/windows-runtime"
jobs="${MUMU_WINDOWS_RUNTIME_JOBS:-4}"

case "$(uname -s)" in
  MINGW*|MSYS*) ;;
  *) echo "build-lgpl-runtime.sh: run this inside MSYS2 UCRT64 on Windows" >&2; exit 1 ;;
esac
test "$(uname -m)" = "x86_64"

for tool in meson ninja cmake make gcc g++ pkg-config python curl tar xz objdump; do
  command -v "$tool" >/dev/null || { echo "missing build tool: $tool" >&2; exit 1; }
done

python="$(command -v python3 || command -v python || true)"
test -n "$python" || { echo "missing build tool: python" >&2; exit 1; }
mkdir -p "$src" "$prefix" "$out/lib"

pkg_config_dir="$prefix/lib/pkgconfig"
if command -v cygpath >/dev/null; then
  pkg_config_dir="$(cygpath -w "$pkg_config_dir")"
fi
export PKG_CONFIG_LIBDIR="$pkg_config_dir"
export PKG_CONFIG_PATH=""

fetch() {
  local component="$1" archive="$2"
  local fields url sha
  fields="$("$python" - "$manifest" "$component" <<'PY'
import json, sys
data = json.load(open(sys.argv[1]))
items = [dict(data['libmpv'], name='mpv')] + data['components'] + data['build_only']
item = next(item for item in items if item['name'] == sys.argv[2])
print(item['source'], item['sha256'])
PY
  )"
  read -r url sha <<< "$fields"
  if [[ ! -f "$src/$archive" ]]; then
    echo "fetching $archive"
    curl --fail --location --retry 3 --max-time 900 "$url" -o "$src/$archive"
  fi
  "$python" - "$src/$archive" "$sha" <<'PY'
import hashlib, sys
with open(sys.argv[1], 'rb') as source:
    actual = hashlib.file_digest(source, 'sha256').hexdigest()
if actual != sys.argv[2]:
    raise SystemExit('source checksum mismatch: ' + actual)
PY
}

extract() {
  local archive="$1" directory="$2"
  if [[ ! -d "$src/$directory" ]]; then
    tar -xf "$src/$archive" -C "$src"
  fi
}

meson_build() {
  local name="$1" source="$2"
  shift 2
  meson setup "$work/$name" "$source" --prefix="$prefix" --libdir=lib \
    --buildtype=release --default-library=shared "$@"
  ninja -C "$work/$name" -j "$jobs" install
}

fetch FriBidi fribidi.tar.xz
extract fribidi.tar.xz fribidi-1.0.16
meson_build fribidi "$src/fribidi-1.0.16" -Ddocs=false -Dtests=false

fetch FreeType freetype.tar.gz
extract freetype.tar.gz freetype-VER-2-13-3
cmake -S "$src/freetype-VER-2-13-3" -B "$work/freetype" -G Ninja \
  -DCMAKE_INSTALL_PREFIX="$prefix" -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=ON \
  -DFT_DISABLE_ZLIB=ON -DFT_DISABLE_BZIP2=ON -DFT_DISABLE_PNG=ON \
  -DFT_DISABLE_HARFBUZZ=ON -DFT_DISABLE_BROTLI=ON
cmake --build "$work/freetype" -j "$jobs"
cmake --install "$work/freetype"

fetch HarfBuzz harfbuzz.tar.gz
extract harfbuzz.tar.gz harfbuzz-15.1.0
meson_build harfbuzz "$src/harfbuzz-15.1.0" -Dglib=disabled -Dgobject=disabled \
  -Dfreetype=disabled -Dcairo=disabled -Dicu=disabled -Dgraphite2=disabled \
  -Dtests=disabled -Ddocs=disabled -Dintrospection=disabled -Dutilities=disabled -Dbenchmark=disabled

fetch libass libass.tar.xz
extract libass.tar.xz libass-0.17.5
(
  cd "$src/libass-0.17.5"
  ./configure --prefix="$prefix" --libdir="$prefix/lib" --disable-static --enable-shared \
    --disable-fontconfig --enable-directwrite --disable-coretext \
    --disable-test --disable-compare
  make -j "$jobs"
  make install
)

fetch libplacebo libplacebo.tar.gz
extract libplacebo.tar.gz libplacebo-7.387.0
fetch fast_float fast_float.tar.gz
extract fast_float.tar.gz fast_float-8.0.0
fetch Vulkan-Headers vulkan-headers.tar.gz
extract vulkan-headers.tar.gz Vulkan-Headers-1.4.363
mkdir -p "$src/libplacebo-7.387.0/3rdparty/fast_float" "$src/libplacebo-7.387.0/3rdparty/Vulkan-Headers"
cp -R "$src/fast_float-8.0.0/include" "$src/libplacebo-7.387.0/3rdparty/fast_float/"
cp -R "$src/Vulkan-Headers-1.4.363/include" "$src/libplacebo-7.387.0/3rdparty/Vulkan-Headers/"
venv="$work/venv"
if [[ ! -x "$venv/Scripts/python.exe" && ! -x "$venv/bin/python" ]]; then
  "$python" -m venv "$venv"
fi
venv_python="$venv/Scripts/python.exe"
[[ -x "$venv_python" ]] || venv_python="$venv/bin/python"
"$venv_python" -m pip install --quiet --disable-pip-version-check jinja2
python_site="$("$venv_python" -c 'import site; print(site.getsitepackages()[0])')"
PYTHONPATH="$python_site" meson_build libplacebo "$src/libplacebo-7.387.0" \
  -Dauto_features=disabled -Dvulkan=disabled -Dopengl=disabled -Dd3d11=disabled \
  -Dglslang=disabled -Dshaderc=disabled -Dlcms=disabled -Ddovi=disabled -Dlibdovi=disabled \
  -Ddemos=false -Dtests=false -Dbench=false -Dfuzz=false
# libplacebo names Vulkan in Requires.private even when disabled.
"$python" - "$prefix/lib/pkgconfig/libplacebo.pc" <<'PY'
from pathlib import Path
import sys
path = Path(sys.argv[1])
path.write_text(path.read_text().replace('Requires.private: vulkan\n', ''))
PY

fetch FFmpeg ffmpeg.tar.xz
extract ffmpeg.tar.xz ffmpeg-9.0.2
(
  cd "$src/ffmpeg-9.0.2"
  ./configure --prefix="$prefix" --libdir="$prefix/lib" --disable-static --enable-shared \
    --disable-programs --disable-doc --disable-gpl --disable-version3 --disable-nonfree \
    --disable-autodetect --enable-schannel --enable-w32threads --disable-debug \
    --target-os=mingw32 --arch=x86_64 --cc=gcc --cxx=g++
  make -j "$jobs"
  make install
)

fetch mpv mpv.tar.gz
extract mpv.tar.gz mpv-0.42.0
meson_build mpv "$src/mpv-0.42.0" -Dgpl=false -Dlibmpv=true -Dcplayer=false \
  -Dbuild-date=false -Dwin32-threads=enabled -Dlua=disabled -Djavascript=disabled \
  -Dcplugins=disabled -Dlibarchive=disabled -Dlibbluray=disabled -Ddvdnav=disabled \
  -Ddvda=disabled -Dcdda=disabled -Drubberband=disabled -Dzimg=disabled \
  -Duchardet=disabled -Djpeg=disabled -Dlcms2=disabled -Dlibcurl=disabled \
  -Dsubrandr=disabled -Dvapoursynth=disabled -Dvulkan=disabled -Dx11=disabled \
  -Dwayland=disabled -Dcaca=disabled -Dsdl2-video=disabled -Dsdl2-audio=disabled \
  -Dsdl2-gamepad=disabled -Dshaderc=disabled -Dspirv-cross=disabled -Dvdpau=disabled \
  -Dvaapi=disabled -Dcuda-hwaccel=disabled -Dcuda-interop=disabled \
  -Dd3d-hwaccel=disabled -Dd3d9-hwaccel=disabled -Dgl-dxinterop-d3d9=disabled \
  -Dios-gl=disabled -Dandroid-media-ndk=disabled -Degl=disabled \
  -Dmacos-cocoa-cb=disabled -Dmacos-media-player=disabled -Dmacos-touchbar=disabled \
  -Dswift-build=disabled -Dplain-gl=disabled -Dgl=disabled

# MPV installs its consumer DLLs in bin; the app ships one flat libmpv/ folder.
for library in "$prefix/bin/"*.dll; do
  [[ -f "$library" ]] && cp "$library" "$prefix/lib/"
done

# LoadLibraryExW resolves a DLL's dependencies from its own directory and
# System32. Keep only the non-system MinGW runtime beside libmpv, and record
# exactly what the PE import table required.
ucrt_bin="$(dirname "$(command -v gcc)")"
collect_runtime_dll() {
  local file="$1" name
  while IFS= read -r name; do
    [[ -n "$name" ]] || continue
    if [[ -f "$ucrt_bin/$name" && ! -f "$prefix/lib/$name" ]]; then
      cp "$ucrt_bin/$name" "$prefix/lib/"
      collect_runtime_dll "$ucrt_bin/$name"
    fi
  done < <(objdump -p "$file" | tr -d '\r' | awk '/DLL Name:/ {print $3}')
}
for library in "$prefix/lib/"*.dll; do
  collect_runtime_dll "$library"
done

rm -f "$out/lib/"*
cp "$prefix/lib/"*.dll "$out/lib/"
mkdir -p "$out/include"
cp -R "$prefix/include/mpv" "$out/include/"

grep -q "CONFIG_SCHANNEL=yes" "$src/ffmpeg-9.0.2/ffbuild/config.mak" || {
  echo "FFmpeg has no SChannel TLS" >&2
  exit 1
}
if grep -qE '^#define CONFIG_GPL 1' "$src/ffmpeg-9.0.2/config.h"; then
  echo "FFmpeg is a GPL build" >&2
  exit 1
fi
if grep -qE '^#define CONFIG_VERSION3 1' "$src/ffmpeg-9.0.2/config.h"; then
  echo "FFmpeg is a version3 build" >&2
  exit 1
fi
grep -q "CONFIG_DIRECTWRITE 1" "$src/libass-0.17.5/config.h" || {
  echo "libass has no DirectWrite font provider" >&2
  exit 1
}

"$python" - "$out/lib" "$out/lib/runtime.json" "$(gcc --version | head -1)" \
  "$(meson --version)" "$(cmake --version | head -1)" <<'PY'
import hashlib, json, pathlib, sys
libdir = pathlib.Path(sys.argv[1])
out = pathlib.Path(sys.argv[2])
files = []
for path in sorted(libdir.glob('*.dll')):
    files.append({
        'name': path.name,
        'bytes': path.stat().st_size,
        'sha256': hashlib.sha256(path.read_bytes()).hexdigest(),
    })
document = {
    'schema': 1,
    'target': 'windows/amd64',
    'features': {
        'tls': 'schannel',
        'subtitles': 'directwrite',
        'audio': 'wasapi',
        'gpl': False,
    },
    'toolchain': {
        'gcc': sys.argv[3],
        'meson': sys.argv[4],
        'cmake': sys.argv[5],
    },
    'files': files,
}
out.write_text(json.dumps(document, indent=2) + '\n')
PY

echo "built pinned Windows amd64 LGPL runtime in $out/lib"
