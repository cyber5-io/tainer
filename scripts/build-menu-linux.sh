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
DEPS="build-essential pkgconf libgtk-4-dev libadwaita-1-dev libgirepository1.0-dev"
PC_MODULES="gtk4 libadwaita-1 gobject-introspection-1.0 gdk-pixbuf-2.0 graphene-gobject-1.0 cairo-gobject pango"

case "$(uname -m)" in
  x86_64) NATIVE=amd64 ;;
  aarch64) NATIVE=arm64 ;;
  *) echo "build-menu-linux: unsupported host architecture $(uname -m)" >&2; exit 1 ;;
esac

# The system pkg-config, never the one an earlier, sudo-less build put in
# $CACHE/bin: that one only knows the libraries unpacked beside it.
for old in "$CACHE/bin" "$CACHE/pk" "$CACHE/dev"; do
  if [ -e "$old" ]; then
    echo "build-menu-linux: note: $CACHE/{bin,pk,dev} are left from an older build and no longer used; remove them with:  rm -rf $CACHE/{bin,pk,dev}" >&2
    break
  fi
done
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
