#!/usr/bin/env bash
# Builds the Linux tray app (cmd/tainer-menu, cgo) on a Debian/Ubuntu host.
# Run from the module root. Never uses sudo: when packages are missing it
# prints the one install line and exits 1.
# Usage: scripts/build-menu-linux.sh <version> [outdir]
# Output: <outdir>/<arch>/tainer-menu plus a VERSION stamp beside it
# (native arch always; arm64 best effort and never fatal).
set -euo pipefail

VERSION="${1:?usage: build-menu-linux.sh <version> [outdir]}"
OUT="${2:-dist/build/menu-linux}"
GO_VERSION="${GO_VERSION:-1.25.5}"
CACHE="$HOME/.cache/tainer-build"
DEPS="build-essential libx11-xcb-dev libxcursor-dev libxfixes-dev pkgconf libwayland-dev libx11-dev libxkbcommon-dev libxkbcommon-x11-dev libegl1-mesa-dev libgles2-mesa-dev libvulkan-dev"
PC_MODULES="egl glesv2 vulkan wayland-egl wayland-client wayland-cursor x11 x11-xcb xcursor xfixes xkbcommon xkbcommon-x11"

case "$(uname -m)" in
  x86_64) NATIVE=amd64 ;;
  aarch64) NATIVE=arm64 ;;
  *) echo "build-menu-linux: unsupported host architecture $(uname -m)" >&2; exit 1 ;;
esac

export PATH="$CACHE/bin:$PATH"
if ! command -v gcc >/dev/null 2>&1 || ! command -v pkg-config >/dev/null 2>&1 || ! pkg-config --exists $PC_MODULES; then
  echo "build-menu-linux: the C toolchain or a dev library is missing (needs gcc, pkg-config and: $PC_MODULES)" >&2
  echo "Install everything with:  sudo apt-get install -y $DEPS" >&2
  exit 1
fi

GO="$CACHE/go/bin/go"
if [ ! -x "$GO" ] || [ "$("$GO" env GOVERSION 2>/dev/null)" != "go$GO_VERSION" ]; then
  echo "==> fetching Go $GO_VERSION into $CACHE"
  mkdir -p "$CACHE"
  TMP="$(mktemp -d "$CACHE/go-bootstrap.XXXXXX")"
  wget -q -O "$TMP/go.tgz" "https://go.dev/dl/go${GO_VERSION}.linux-${NATIVE}.tar.gz"
  wget -q -O "$TMP/go.sha256" "https://go.dev/dl/go${GO_VERSION}.linux-${NATIVE}.tar.gz.sha256"
  echo "$(cat "$TMP/go.sha256")  $TMP/go.tgz" | sha256sum -c - >/dev/null
  tar -C "$TMP" -xzf "$TMP/go.tgz"
  rm -rf "$CACHE/go"
  mv "$TMP/go" "$CACHE/go"
  rm -rf "$TMP"
fi

LDFLAGS="-s -w -X main.version=$VERSION"
rm -rf "$OUT"

echo "==> linux/$NATIVE (native)"
mkdir -p "$OUT/$NATIVE"
CGO_ENABLED=1 "$GO" build -trimpath -ldflags "$LDFLAGS" -o "$OUT/$NATIVE/tainer-menu" ./cmd/tainer-menu
printf '%s\n' "$VERSION" > "$OUT/$NATIVE/VERSION"

build_arm64() {
  local cc=aarch64-linux-gnu-gcc pcdir=/usr/lib/aarch64-linux-gnu/pkgconfig:/usr/share/pkgconfig
  command -v "$cc" >/dev/null 2>&1 || { echo "$cc not installed (needs the arm64 cross toolchain plus :arm64 dev libraries)"; return 1; }
  PKG_CONFIG_LIBDIR="$pcdir" pkg-config --exists $PC_MODULES || { echo "arm64 dev libraries missing (dpkg --add-architecture arm64, then install the :arm64 variants of: $DEPS)"; return 1; }
  mkdir -p "$OUT/arm64" || return 1
  CGO_ENABLED=1 GOARCH=arm64 CC="$cc" PKG_CONFIG_LIBDIR="$pcdir" "$GO" build -trimpath -ldflags "$LDFLAGS" -o "$OUT/arm64/tainer-menu" ./cmd/tainer-menu || { echo "arm64 build failed"; return 1; }
  printf '%s\n' "$VERSION" > "$OUT/arm64/VERSION"
}

if [ "$NATIVE" = amd64 ]; then
  echo "==> linux/arm64 (cross, best effort)"
  if ! reason="$(build_arm64 2>&1)"; then
    rm -rf "$OUT/arm64"
    echo "==> linux/arm64 skipped: $reason" >&2
  fi
fi
