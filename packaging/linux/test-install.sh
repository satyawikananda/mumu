#!/usr/bin/env bash
# Install, launch, upgrade and uninstall one Linux package in a clean
# container, and prove it does not need Go, MyGo or a system libmpv.
#
# Usage:
#   packaging/linux/test-install.sh <deb|rpm|arch|tar> <stage> [previous-stage]
#
# The stage is build/linux-amd64 (or build/swpresent/linux-amd64). The
# previous stage is optional and makes the upgrade check run; CI builds a
# synthetic 0.0.9 stage for it.
#
# Environment:
#   MUMU_TEST_IMAGE      image reference, digest-pinned in CI
#   MUMU_CONTAINER_ENGINE docker or podman (default docker)
#   MUMU_TEST_KEEP=1     keep the container for inspection
#
# This is not GUI proof: it checks installation, desktop files, the bundled
# runtime and data preservation. A real desktop X11/Wayland run is manual.

set -euo pipefail

mode="${1:?usage: test-install.sh <deb|rpm|arch|tar> <stage> [previous-stage]}"
stage="${2:?usage: test-install.sh <deb|rpm|arch|tar> <stage> [previous-stage]}"
previous="${3:-}"

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
engine="${MUMU_CONTAINER_ENGINE:-docker}"
name="mumu-linux-test-$$"

case "$mode" in
  deb | rpm | arch | tar) ;;
  *)
    echo "unknown mode: $mode (want deb, rpm, arch or tar)" >&2
    exit 2
    ;;
esac

stage="$(cd "$stage" && pwd)"
if [[ -n "$previous" ]]; then
  previous="$(cd "$previous" && pwd)"
fi

image="${MUMU_TEST_IMAGE:-}"
if [[ -z "$image" ]]; then
  case "$mode" in
    deb) image="ubuntu:24.04" ;;
    rpm) image="fedora:43" ;;
    arch) image="archlinux:base-devel" ;;
    tar) image="ubuntu:22.04" ;;
  esac
fi

command -v "$engine" >/dev/null || {
  echo "missing container engine: $engine" >&2
  exit 1
}

fail() {
  echo "FAIL: $1" >&2
  "$engine" logs "$name" 2>&1 | tail -40 >&2 || true
  exit 1
}

cleanup() {
  if [[ "${MUMU_TEST_KEEP:-0}" = "1" ]]; then
    echo "container $name kept for inspection" >&2
    return
  fi
  "$engine" rm -f "$name" >/dev/null 2>&1 || true
}
trap cleanup EXIT

require_stage() {
  local dir="$1" label="$2"
  test -f "$dir/mumu" || fail "$label has no mumu executable"
  test -f "$dir/mumu.desktop" || fail "$label has no desktop entry"
  test -f "$dir/install.sh" || fail "$label has no install.sh"
  case "$mode" in
    deb) compgen -G "$dir/mumu_*_amd64.deb" >/dev/null || fail "$label has no Debian package" ;;
    rpm) compgen -G "$dir/mumu-*.x86_64.rpm" >/dev/null || fail "$label has no RPM package" ;;
    arch)
      test -f "$dir/PKGBUILD" || fail "$label has no PKGBUILD"
      compgen -G "$dir/mumu-*-linux-amd64.tar.gz" >/dev/null || fail "$label has no archive"
      ;;
    tar) compgen -G "$dir/mumu-*-linux-amd64.tar.gz" >/dev/null || fail "$label has no archive" ;;
  esac
}

require_stage "$stage" "stage"
if [[ -n "$previous" ]]; then
  require_stage "$previous" "previous stage"
fi

echo "starting $image for $mode"
pull_attempt=1
while :; do
  if "$engine" pull --platform linux/amd64 "$image" >/dev/null; then
    break
  fi
  if [[ "$pull_attempt" -ge 3 ]]; then
    fail "cannot pull $image after $pull_attempt attempts"
  fi
  echo "pull failed, retrying in $((pull_attempt * 10))s" >&2
  sleep $((pull_attempt * 10))
  pull_attempt=$((pull_attempt + 1))
done
mounts=(-v "$stage:/pkg:ro")
if [[ -n "$previous" ]]; then
  mounts+=(-v "$previous:/prev:ro")
fi
"$engine" run -d --name "$name" --platform linux/amd64 "${mounts[@]}" "$image" sleep infinity >/dev/null

for _ in $(seq 1 50); do
  if "$engine" exec "$name" true >/dev/null 2>&1; then
    break
  fi
  sleep 0.1
done

install_package() {
  local dir="$1"
  case "$mode" in
    deb)
      "$engine" exec -e DIR="$dir" -e DEBIAN_FRONTEND=noninteractive "$name" sh -c '
        set -e
        apt-get update -qq
        apt-get install -y "$DIR"/mumu_*_amd64.deb
      '
      ;;
    rpm)
      "$engine" exec -e DIR="$dir" "$name" sh -c '
        set -e
        dnf install -y "$DIR"/mumu-*.x86_64.rpm
      '
      ;;
    arch)
      "$engine" exec -e DIR="$dir" "$name" sh -c '
        set -e
        id tester >/dev/null 2>&1 || useradd -m -s /bin/sh tester
        pacman -S --needed --noconfirm gtk3 alsa-lib libpulse openssl fontconfig gcc-libs
        rm -rf /tmp/arch-build
        mkdir -p /tmp/arch-build
        cp "$DIR"/PKGBUILD "$DIR"/mumu-*.tar.gz "$DIR"/mumu-*x*.png /tmp/arch-build/
        chown -R tester /tmp/arch-build
        su tester -s /bin/sh -c "cd /tmp/arch-build && makepkg --noconfirm"
        pacman -U --noconfirm /tmp/arch-build/mumu-*.pkg.tar.zst
      '
      ;;
    tar)
      "$engine" exec -e DIR="$dir" -e HOME="/home/mumu/Jöhn Ünï" "$name" sh -c '
        set -e
        id tester >/dev/null 2>&1 || useradd -m -s /bin/sh tester
        mkdir -p "$HOME"
        chown -R tester:tester "$HOME"
        su -m tester -s /bin/sh -c "sh \"$DIR/install.sh\""
      '
      ;;
  esac
}

install_tools() {
  case "$mode" in
    deb | tar)
      "$engine" exec -e DEBIAN_FRONTEND=noninteractive "$name" sh -c '
        set -e
        apt-get update -qq
        apt-get install -y desktop-file-utils
      '
      ;;
    rpm)
      "$engine" exec "$name" sh -c '
        set -e
        dnf install -y desktop-file-utils
      '
      ;;
    arch)
      "$engine" exec "$name" sh -c '
        set -e
        pacman -Syu --noconfirm desktop-file-utils
      '
      ;;
  esac
}

install_tar_runtime_deps() {
  "$engine" exec -e DEBIAN_FRONTEND=noninteractive "$name" sh -c '
    set -e
    apt-get update -qq
    asound=libasound2
    ssl=libssl3
    apt-cache show libasound2t64 >/dev/null 2>&1 && asound=libasound2t64
    apt-cache show libssl3t64 >/dev/null 2>&1 && ssl=libssl3t64
    apt-get install -y libgtk-3-0 libpulse0 libfontconfig1 libstdc++6 libgcc-s1 "$asound" "$ssl"
  '
}

check_metadata() {
  case "$mode" in
    deb)
      "$engine" exec -e DIR=/pkg "$name" sh -c '
        set -e
        depends="$(dpkg-deb -f "$DIR"/mumu_*_amd64.deb Depends)"
        echo "$depends"
        echo "$depends" | grep -q libasound2
        echo "$depends" | grep -q libpulse0
        echo "$depends" | grep -q libssl3
        echo "$depends" | grep -q libfontconfig1
        echo "$depends" | grep -q libstdc++6
        echo "$depends" | grep -q libgcc-s1
        echo "$depends" | grep -q zlib1g
        if echo "$depends" | grep -qi webkit; then
          echo "the package depends on WebKitGTK" >&2
          exit 1
        fi
      '
      ;;
    rpm)
      "$engine" exec -e DIR=/pkg "$name" sh -c '
        set -e
        requires="$(rpm -qpR "$DIR"/mumu-*.x86_64.rpm)"
        echo "$requires"
        echo "$requires" | grep -q "libasound.so.2()(64bit)"
        echo "$requires" | grep -q "libpulse.so.0()(64bit)"
        echo "$requires" | grep -q "libssl.so.3()(64bit)"
        echo "$requires" | grep -q "libcrypto.so.3()(64bit)"
        echo "$requires" | grep -q "libfontconfig.so.1()(64bit)"
        echo "$requires" | grep -q "libstdc++.so.6()(64bit)"
        echo "$requires" | grep -q "libz.so.1()(64bit)"
        if echo "$requires" | grep -qi webkit; then
          echo "the package requires WebKitGTK" >&2
          exit 1
        fi
      '
      ;;
    arch)
      "$engine" exec "$name" sh -c '
        set -e
        depends="$(pacman -Qi mumu)"
        echo "$depends"
        echo "$depends" | grep -q "alsa-lib"
        echo "$depends" | grep -q "libpulse"
        echo "$depends" | grep -q "openssl"
        echo "$depends" | grep -q "fontconfig"
        echo "$depends" | grep -q "gcc-libs"
        echo "$depends" | grep -q "zlib"
        if echo "$depends" | grep -qi webkit2gtk; then
          echo "the package depends on WebKitGTK" >&2
          exit 1
        fi
      '
      ;;
    tar)
      # The tarball declares nothing; install.sh warns only when WebKitGTK is
      # needed. Nothing to check here.
      ;;
  esac
}

check_diagnostics() {
  local home="$1" app="$2" bundle="$3"
  local script='
    set -e
    ldd "$BUNDLE/libmpv.so.2" >/tmp/ldd.out 2>&1 || {
      cat /tmp/ldd.out >&2
      exit 1
    }
    cat /tmp/ldd.out
    if grep -q "not found" /tmp/ldd.out; then
      echo "libmpv has unresolved dependencies" >&2
      exit 1
    fi
    if ! LD_BIND_NOW=1 ldd -r "$BUNDLE/libmpv.so.2" >/tmp/lddr.out 2>&1; then
      cat /tmp/lddr.out >&2
      exit 1
    fi
    rm -f /tmp/diag.json
    if ! "$APP" --diagnostics --json - >/tmp/diag.json 2>/tmp/diag.err; then
      cat /tmp/diag.err >&2
      cat /tmp/diag.json >&2
      LD_DEBUG=libs "$APP" --diagnostics --json - >/dev/null 2>/tmp/lddebug.err || true
      tail -120 /tmp/lddebug.err >&2
      exit 1
    fi
    grep -q "\"name\": \"runtime\"" /tmp/diag.json
    grep -A2 "\"name\": \"runtime\"" /tmp/diag.json | grep -q "\"status\": \"ok\""
    grep -A2 "\"name\": \"storage\"" /tmp/diag.json | grep -q "\"status\": \"ok\""
    grep -q "$BUNDLE" /tmp/diag.json
  '
  if [[ "$mode" = "tar" ]]; then
    "$engine" exec -u tester -e HOME="$home" -e APP="$app" -e BUNDLE="$bundle" "$name" sh -c "$script"
  else
    "$engine" exec -e HOME="$home" -e APP="$app" -e BUNDLE="$bundle" "$name" sh -c "$script"
  fi
}

mark_data() {
  local home="$1"
  local script='
    set -e
    config="${XDG_CONFIG_HOME:-$HOME/.config}/Mumu"
    mkdir -p "$config"
    printf "preserve me\n" >"$config/upgrade-marker"
    test -f "$config/mumu.db"
  '
  if [[ "$mode" = "tar" ]]; then
    "$engine" exec -u tester -e HOME="$home" "$name" sh -c "$script"
  else
    "$engine" exec -e HOME="$home" "$name" sh -c "$script"
  fi
}

assert_data() {
  local home="$1"
  local script='
    set -e
    config="${XDG_CONFIG_HOME:-$HOME/.config}/Mumu"
    test -f "$config/mumu.db"
    test "$(cat "$config/upgrade-marker")" = "preserve me"
  '
  if [[ "$mode" = "tar" ]]; then
    "$engine" exec -u tester -e HOME="$home" "$name" sh -c "$script"
  else
    "$engine" exec -e HOME="$home" "$name" sh -c "$script"
  fi
}

check_desktop_package() {
  "$engine" exec "$name" sh -c '
    set -e
    desktop-file-validate /usr/share/applications/mumu.desktop
    test -f /usr/share/icons/hicolor/256x256/apps/mumu.png
    test -f /usr/share/icons/hicolor/512x512/apps/mumu.png
    test "$(readlink -f /usr/bin/mumu)" = /opt/mumu/mumu
  '
}

check_desktop_tar() {
  local home="$1"
  "$engine" exec -e HOME="$home" "$name" sh -c '
    set -e
    desktop-file-validate "$HOME/.local/share/applications/mumu.desktop"
    grep -q "Icon=$HOME/.local/mumu.app/mumu.png" "$HOME/.local/share/applications/mumu.desktop"
    test -x "$HOME/.local/bin/mumu"
  '
}

uninstall() {
  local home="$1"
  case "$mode" in
    deb)
      "$engine" exec -e DEBIAN_FRONTEND=noninteractive "$name" sh -c '
        set -e
        apt-get remove -y mumu
      '
      ;;
    rpm)
      "$engine" exec "$name" sh -c '
        set -e
        dnf remove -y mumu
      '
      ;;
    arch)
      "$engine" exec "$name" sh -c '
        set -e
        pacman -R --noconfirm mumu
      '
      ;;
    tar)
      "$engine" exec -e HOME="/home/mumu/Jöhn Ünï" "$name" sh -c '
        su -m tester -s /bin/sh -c "sh /pkg/install.sh --uninstall"
      '
      ;;
  esac
}

assert_removed() {
  local home="$1"
  case "$mode" in
    tar)
      "$engine" exec -e HOME="$home" "$name" sh -c '
        set -e
        test ! -e "$HOME/.local/mumu.app"
        test ! -e "$HOME/.local/bin/mumu"
      '
      ;;
    *)
      "$engine" exec "$name" sh -c '
        set -e
        test ! -e /opt/mumu
        test ! -e /usr/bin/mumu
        test ! -e /usr/share/applications/mumu.desktop
      '
      ;;
  esac
}

echo "installing tools"
install_tools
if [[ "$mode" = "tar" ]]; then
  install_tar_runtime_deps
  home="/home/mumu/Jöhn Ünï"
  app="$home/.local/mumu.app/mumu"
  bundle="$home/.local/mumu.app/libmpv"
else
  home="/root"
  app="/opt/mumu/mumu"
  bundle="/opt/mumu/libmpv"
fi

if [[ -n "$previous" ]]; then
  echo "installing the previous version"
  install_package /prev
  check_diagnostics "$home" "$app" "$bundle"
  mark_data "$home"
fi

echo "installing the current version"
install_package /pkg
check_metadata

if [[ "$mode" = "tar" ]]; then
  check_desktop_tar "$home"
else
  check_desktop_package
fi

echo "checking the runtime, storage and desktop entry"
check_diagnostics "$home" "$app" "$bundle"

if [[ -n "$previous" ]]; then
  echo "checking the upgrade preserved the library"
  assert_data "$home"
else
  mark_data "$home"
fi

echo "checking the installed app without a network"
if ! "$engine" network disconnect bridge "$name" >/dev/null 2>&1; then
  fail "could not disconnect the container network"
fi
check_diagnostics "$home" "$app" "$bundle"

echo "uninstalling"
uninstall "$home"
assert_removed "$home"
assert_data "$home"

echo "PASS: $mode on $image"
