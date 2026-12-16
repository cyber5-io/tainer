#!/usr/bin/env bash
# Builds the Linux tray app (cmd/tainer-menu, cgo) on a Debian/Ubuntu host.
# Run from the module root. Never uses sudo: when packages are missing it
# prints the one install line and exits 1.
# Usage: scripts/build-menu-linux.sh <version> [outdir]
# Output: <outdir>/<arch>/tainer-menu (native arch always; arm64 best effort).
set -euo pipefail

VERSION="${1:?usage: build-menu-linux.sh <version> [outdir]}"
OUT="${2:-dist/build/menu-linux}"
GO_VERSION="${GO_VERSION:-1.25.5}"
CACHE="$HOME/.cache/tainer-build"
DEPS="build-essential libx11-xcb-dev libxcursor-dev libxfixes-dev pkgconf libwayland-dev libx11-dev libxkbcommon-dev libxkbcommon-x11-dev libegl1-mesa-dev libgles2-mesa-dev libvulkan-dev"

case "$(uname -m)" in
  x86_64) NATIVE=amd64 ;;
  aarch64) NATIVE=arm64 ;;
  *) echo "build-menu-linux: unsupported host architecture $(uname -m)" >&2; exit 1 ;;
esac

export PATH="$CACHE/bin:$PATH"
PC_MODULES="egl glesv2 vulkan wayland-egl wayland-client wayland-cursor x11 x11-xcb xcursor xfixes xkbcommon xkbcommon-x11"
if ! command -v gcc >/dev/null 2>&1 || ! command -v pkg-config >/dev/null 2>&1 || ! pkg-config --exists $PC_MODULES; then
  echo "build-menu-linux: the C toolchain or a dev library is missing (needs gcc, pkg-config and: $PC_MODULES)" >&2
  echo "Install everything with:  sudo apt-get install -y $DEPS" >&2
  exit 1
fi

GO="$CACHE/go/bin/go"
if [ ! -x "$GO" ]; then
  echo "==> fetching Go $GO_VERSION into $CACHE"
  mkdir -p "$CACHE"
  wget -q -O "$CACHE/go.tgz" "https://go.dev/dl/go${GO_VERSION}.linux-${NATIVE}.tar.gz"
  tar -C "$CACHE" -xzf "$CACHE/go.tgz"
  rm -f "$CACHE/go.tgz"
fi

echo "==> linux/$NATIVE (native)"
mkdir -p "$OUT/$NATIVE"
CGO_ENABLED=1 "$GO" build -trimpath -ldflags "-X main.version=$VERSION" -o "$OUT/$NATIVE/tainer-menu" ./cmd/tainer-menu

if [ "$NATIVE" = amd64 ]; then
  CROSS_CC=aarch64-linux-gnu-gcc
  if ! command -v "$CROSS_CC" >/dev/null 2>&1; then
    echo "==> linux/arm64 skipped: $CROSS_CC not installed (needs the arm64 cross toolchain plus :arm64 dev libraries)" >&2
  elif ! dpkg -s libwayland-dev:arm64 libx11-dev:arm64 libxkbcommon-dev:arm64 libxkbcommon-x11-dev:arm64 libegl1-mesa-dev:arm64 libgles2-mesa-dev:arm64 libvulkan-dev:arm64 >/dev/null 2>&1; then
    echo "==> linux/arm64 skipped: arm64 dev libraries missing (dpkg --add-architecture arm64, then install the :arm64 variants of the dev packages)" >&2
  else
    echo "==> linux/arm64 (cross)"
    mkdir -p "$OUT/arm64"
    CGO_ENABLED=1 GOARCH=arm64 CC="$CROSS_CC" PKG_CONFIG_PATH=/usr/lib/aarch64-linux-gnu/pkgconfig "$GO" build -trimpath -ldflags "-X main.version=$VERSION" -o "$OUT/arm64/tainer-menu" ./cmd/tainer-menu
  fi
fi
