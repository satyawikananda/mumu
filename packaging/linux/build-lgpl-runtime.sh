#!/usr/bin/env bash
# Build the pinned LGPL libmpv runtime for Linux amd64.
#
# The default path runs the build inside the Ubuntu 22.04 container pinned in
# packaging/linux/builder.json, which fixes the glibc 2.35 symbol baseline.
# MUMU_LINUX_RUNTIME_NATIVE=1 builds on the current Linux x86-64 host instead,
# which is how the container re-enters this script; a host that is not Ubuntu
# 22.04 needs MUMU_LINUX_RUNTIME_ALLOW_HOST=1 and produces its own baseline.
#
# Source pins live in packaging/macos/mpv-runtime.json; this script owns the
# Linux build flags. It is a maintainer and CI command, never a user
# requirement.
#
# Output:
#   build/linux-runtime/lib        flat SONAME libraries plus runtime.json
#   build/linux-runtime/include    mpv headers for the ABI probe
#
# Requirements inside the builder: gcc, g++, make, meson, ninja, cmake,
# pkg-config, python, curl, tar, xz, readelf, and the development packages in
# builder.json.

set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
builder="$root/packaging/linux/builder.json"
manifest="$root/packaging/macos/mpv-runtime.json"
work="${MUMU_LINUX_RUNTIME_WORK:-$root/build/linux-runtime-work}"
out="${MUMU_LINUX_RUNTIME_OUT:-$root/build/linux-runtime}"
jobs="${MUMU_LINUX_RUNTIME_JOBS:-4}"

builder_value() {
  python3 - "$builder" "$1" <<'PY'
import json, sys
with open(sys.argv[1], encoding="utf-8") as source:
    value = json.load(source)
for part in sys.argv[2].split("."):
    value = value[part]
print(value)
PY
}

if [[ "${MUMU_LINUX_RUNTIME_NATIVE:-0}" != "1" ]]; then
  command -v python3 >/dev/null || {
    echo "python3 is required" >&2
    exit 1
  }
  image="$(builder_value image)"
  digest="$(builder_value digest)"
  platform="$(builder_value platform)"

  engine="${MUMU_CONTAINER_ENGINE:-docker}"
  command -v "$engine" >/dev/null || {
    echo "missing container engine: $engine" >&2
    echo "install Docker, or run this on Linux with MUMU_LINUX_RUNTIME_NATIVE=1" >&2
    exit 1
  }
  reference="$image"
  if [[ -n "$digest" ]]; then
    reference="$image@$digest"
  fi
  attempt=1
  while :; do
    if "$engine" pull --platform "$platform" "$reference"; then
      break
    fi
    if [[ "$attempt" -ge 3 ]]; then
      echo "cannot pull $reference after $attempt attempts" >&2
      exit 1
    fi
    echo "pull failed, retrying in $((attempt * 10))s" >&2
    sleep $((attempt * 10))
    attempt=$((attempt + 1))
  done
  "$engine" run --rm --platform "$platform" \
    -v "$root:/src" -w /src \
    -e MUMU_LINUX_RUNTIME_NATIVE=1 \
    -e MUMU_LINUX_RUNTIME_WORK=/src/build/linux-runtime-work \
    -e MUMU_LINUX_RUNTIME_OUT=/src/build/linux-runtime \
    -e MUMU_LINUX_RUNTIME_JOBS="$jobs" \
    "$reference" bash packaging/linux/build-lgpl-runtime.sh
  exit
fi

case "$(uname -s)" in
  Linux) ;;
  *) echo "build-lgpl-runtime.sh: native mode needs Linux" >&2; exit 1 ;;
esac
test "$(uname -m)" = x86_64 || {
  echo "build-lgpl-runtime.sh: native mode needs an x86_64 host" >&2
  exit 1
}

# The pinned image has no python3, but reading builder.json and the build
# packages needs it. Install it first; the package list repeats it harmlessly.
if [[ "$(id -u)" = 0 ]]; then
  export DEBIAN_FRONTEND=noninteractive
  apt-get update
  apt-get install -y --no-install-recommends python3
fi
command -v python3 >/dev/null || {
  echo "python3 is required" >&2
  exit 1
}
image="$(builder_value image)"
digest="$(builder_value digest)"
baseline="$(builder_value glibc)"
platform="$(builder_value platform)"

if [[ "$(id -u)" = 0 ]]; then
  mapfile -t packages < <(python3 - "$builder" <<'PY'
import json, sys
with open(sys.argv[1], encoding="utf-8") as source:
    print("\n".join(json.load(source)["packages"]))
PY
  )
  apt-get install -y --no-install-recommends "${packages[@]}"
fi

if ! grep -q '^ID=ubuntu' /etc/os-release || ! grep -q '^VERSION_ID="22.04"' /etc/os-release; then
  if [[ "${MUMU_LINUX_RUNTIME_ALLOW_HOST:-0}" != "1" ]]; then
    echo "build-lgpl-runtime.sh: this host is not Ubuntu 22.04, so its baseline is not $baseline" >&2
    echo "use the pinned container, or set MUMU_LINUX_RUNTIME_ALLOW_HOST=1 to record the host as-is" >&2
    exit 1
  fi
fi

mkdir -p "$work" "$out/lib" "$out/include"
rm -rf "$out/lib"/* "$out/include"/* "$out/source-manifest.json"

prefix="$work/prefix"
src="$work/src"
mkdir -p "$prefix" "$src"

venv="$work/venv"
if [[ ! -x "$venv/bin/python" ]]; then
  python3 -m venv "$venv"
fi
"$venv/bin/pip" install --quiet --disable-pip-version-check "meson==1.12.1" jinja2
export PATH="$venv/bin:$PATH"
python_site="$("$venv/bin/python" -c 'import site; print(site.getsitepackages()[0])')"

for tool in meson ninja cmake make gcc g++ pkg-config python3 curl tar xz readelf; do
  command -v "$tool" >/dev/null || { echo "missing build tool: $tool" >&2; exit 1; }
done

export PKG_CONFIG_PATH="$prefix/lib/pkgconfig"
unset PKG_CONFIG_LIBDIR PKG_CONFIG_SYSROOT_DIR 2>/dev/null || true
export LDFLAGS="-Wl,-rpath,\$ORIGIN"

fetch() {
  local component="$1" archive="$2"
  local fields url sha
  fields="$(python3 - "$manifest" "$component" <<'PY'
import json, sys
with open(sys.argv[1], encoding="utf-8") as source:
    data = json.load(source)
items = [dict(data["libmpv"], name="mpv")] + data["components"] + data["build_only"]
item = next(item for item in items if item["name"] == sys.argv[2])
print(item["source"], item["sha256"])
PY
  )"
  read -r url sha <<< "$fields"
  if [[ ! -f "$src/$archive" ]]; then
    curl --fail --location --retry 3 --max-time 900 "$url" -o "$src/$archive"
  fi
  python3 - "$src/$archive" "$sha" <<'PY'
import hashlib, sys
digest = hashlib.sha256()
with open(sys.argv[1], "rb") as source:
    for chunk in iter(lambda: source.read(1024 * 1024), b""):
        digest.update(chunk)
if digest.hexdigest() != sys.argv[2]:
    raise SystemExit("source checksum mismatch: " + digest.hexdigest())
PY
}

extract() {
  local archive="$1" directory="$2"
  if [[ ! -d "$src/$directory" ]]; then tar -xf "$src/$archive" -C "$src"; fi
}

meson_build() {
  local name="$1" source="$2"
  shift 2
  rm -rf "$work/$name"
  meson setup "$work/$name" "$source" --prefix="$prefix" --libdir=lib \
    --buildtype=release --default-library=shared \
    -Dc_link_args="-Wl,-rpath,\$ORIGIN" \
    "$@"
  ninja -C "$work/$name" -j "$jobs" install
}

meson_build_cpp() {
  local name="$1" source="$2"
  shift 2
  rm -rf "$work/$name"
  meson setup "$work/$name" "$source" --prefix="$prefix" --libdir=lib \
    --buildtype=release --default-library=shared \
    -Dc_link_args="-Wl,-rpath,\$ORIGIN" \
    -Dcpp_link_args="-Wl,-rpath,\$ORIGIN" \
    "$@"
  ninja -C "$work/$name" -j "$jobs" install
}

fetch FriBidi fribidi.tar.xz
extract fribidi.tar.xz fribidi-1.0.16
meson_build fribidi "$src/fribidi-1.0.16" -Ddocs=false -Dtests=false

fetch FreeType freetype.tar.gz
extract freetype.tar.gz freetype-VER-2-13-3
rm -rf "$work/freetype"
cmake -S "$src/freetype-VER-2-13-3" -B "$work/freetype" -G Ninja \
  -DCMAKE_INSTALL_PREFIX="$prefix" -DCMAKE_INSTALL_LIBDIR=lib \
  -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=ON \
  -DCMAKE_SHARED_LINKER_FLAGS="-Wl,-rpath,\$ORIGIN" \
  -DFT_DISABLE_ZLIB=ON -DFT_DISABLE_BZIP2=ON -DFT_DISABLE_PNG=ON \
  -DFT_DISABLE_HARFBUZZ=ON -DFT_DISABLE_BROTLI=ON
cmake --build "$work/freetype" -j "$jobs"
cmake --install "$work/freetype"

fetch HarfBuzz harfbuzz.tar.gz
extract harfbuzz.tar.gz harfbuzz-15.1.0
meson_build harfbuzz "$src/harfbuzz-15.1.0" -Dglib=disabled -Dgobject=disabled \
  -Dfreetype=disabled -Dcairo=disabled -Dicu=disabled -Dgraphite2=disabled \
  -Draster=disabled -Dvector=disabled \
  -Dtests=disabled -Ddocs=disabled -Dintrospection=disabled -Dutilities=disabled -Dbenchmark=disabled

fetch libass libass.tar.xz
extract libass.tar.xz libass-0.17.5
(
  cd "$src/libass-0.17.5"
  ./configure --prefix="$prefix" --libdir="$prefix/lib" --disable-static --enable-shared \
    --enable-fontconfig --disable-coretext --disable-directwrite \
    --disable-require-system-font-provider --disable-test --disable-compare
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
PYTHONPATH="$python_site" meson_build_cpp libplacebo "$src/libplacebo-7.387.0" \
  -Dauto_features=disabled -Dvulkan=disabled -Dopengl=disabled -Dd3d11=disabled \
  -Dglslang=disabled -Dshaderc=disabled -Dlcms=disabled -Ddovi=disabled -Dlibdovi=disabled \
  -Ddemos=false -Dtests=false -Dbench=false -Dfuzz=false
# libplacebo names Vulkan in Requires.private even without a Vulkan backend. The
# runtime links no Vulkan library.
python3 - "$prefix/lib/pkgconfig/libplacebo.pc" <<'PY'
from pathlib import Path
import sys
path = Path(sys.argv[1])
path.write_text(path.read_text().replace("Requires.private: vulkan\n", ""))
PY

fetch FFmpeg ffmpeg.tar.xz
extract ffmpeg.tar.xz ffmpeg-9.0.2
(
  cd "$src/ffmpeg-9.0.2"
  ./configure --prefix="$prefix" --libdir="$prefix/lib" --disable-static --enable-shared \
    --disable-programs --disable-doc --disable-gpl --disable-version3 --disable-nonfree \
    --disable-autodetect --enable-openssl --disable-debug \
    --extra-ldflags="-Wl,-rpath,\$ORIGIN"
  make -j "$jobs"
  make install
)

fetch mpv mpv.tar.gz
extract mpv.tar.gz mpv-0.42.0
meson_build mpv "$src/mpv-0.42.0" -Dgpl=false -Dlibmpv=true -Dcplayer=false \
  -Dbuild-date=false -Dlua=disabled -Djavascript=disabled -Dcplugins=disabled \
  -Dlibarchive=disabled -Dlibbluray=disabled -Ddvdnav=disabled -Ddvda=disabled \
  -Dcdda=disabled -Drubberband=disabled -Dzimg=disabled -Duchardet=disabled \
  -Djpeg=disabled -Dlcms2=disabled -Dlibcurl=disabled -Dsubrandr=disabled \
  -Dvapoursynth=disabled -Dvulkan=disabled -Dx11=disabled -Dwayland=disabled \
  -Dcaca=disabled -Dsdl2-video=disabled -Dsdl2-audio=disabled -Dsdl2-gamepad=disabled \
  -Dshaderc=disabled -Dspirv-cross=disabled -Dvdpau=disabled -Dvaapi=disabled \
  -Dcuda-hwaccel=disabled -Dcuda-interop=disabled -Dd3d-hwaccel=disabled \
  -Dd3d9-hwaccel=disabled -Dgl-dxinterop-d3d9=disabled -Dios-gl=disabled \
  -Dandroid-media-ndk=disabled -Degl=disabled -Dmacos-cocoa-cb=disabled \
  -Dmacos-media-player=disabled -Dmacos-touchbar=disabled -Dswift-build=disabled \
  -Dplain-gl=disabled -Dgl=disabled -Dalsa=enabled -Dpulse=enabled -Dpipewire=disabled

grep -q "CONFIG_OPENSSL=yes" "$src/ffmpeg-9.0.2/ffbuild/config.mak" || {
  echo "FFmpeg has no OpenSSL TLS" >&2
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
grep -q "CONFIG_FONTCONFIG 1" "$src/libass-0.17.5/config.h" || {
  echo "libass has no fontconfig provider" >&2
  exit 1
}
grep -q "HAVE_ALSA 1" "$work/mpv/config.h" || {
  echo "mpv has no ALSA output" >&2
  exit 1
}
grep -q "HAVE_PULSE 1" "$work/mpv/config.h" || {
  echo "mpv has no PulseAudio output" >&2
  exit 1
}
test -e "$prefix/lib/libmpv.so" || {
  echo "mpv did not install libmpv" >&2
  exit 1
}

python3 - "$manifest" "$out/source-manifest.json" "$image" "$digest" <<'PY'
import json, sys
with open(sys.argv[1], encoding="utf-8") as source:
    pins = json.load(source)
document = {
    "target": "linux/amd64",
    "build_script": "packaging/linux/build-lgpl-runtime.sh",
    "builder": {"image": sys.argv[3], "digest": sys.argv[4]},
    "source_pins": pins,
}
with open(sys.argv[2], "w", encoding="utf-8") as output:
    json.dump(document, output, indent=2)
    output.write("\n")
PY

python3 "$root/packaging/linux/stage_runtime.py" \
  --libdir "$prefix/lib" \
  --out "$out/lib" \
  --include "$prefix/include" \
  --include-out "$out/include" \
  --baseline "$baseline" \
  --image "$image" \
  --digest "$digest" \
  --gcc "$(gcc --version | head -1)" \
  --meson "$(meson --version)" \
  --cmake "$(cmake --version | head -1)" \
  --source-manifest "$out/source-manifest.json"

echo "built pinned Linux amd64 LGPL runtime in $out"
