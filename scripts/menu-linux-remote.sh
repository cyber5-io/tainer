#!/usr/bin/env bash
# Builds the Linux tray app on a Linux box over ssh and pulls the binaries
# back to <outdir>/<arch>/tainer-menu (with their VERSION stamps).
# Usage: scripts/menu-linux-remote.sh <version> [outdir]
# Host: TAINER_LINUX_BUILDER (default lenineto@10.0.4.226).
set -euo pipefail

VERSION="${1:?usage: menu-linux-remote.sh <version> [outdir]}"
HOST="${TAINER_LINUX_BUILDER:-lenineto@10.0.4.226}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="${2:-$ROOT/dist/build/menu-linux}"
REMOTE_DIR=".cache/tainer-build/src"
SSH_OPTS="-o BatchMode=yes -o ConnectTimeout=10"

echo "==> syncing to $HOST"
ssh $SSH_OPTS "$HOST" "mkdir -p $REMOTE_DIR"
rsync -az --delete -e "ssh $SSH_OPTS" --exclude /.git --exclude /.worktrees --exclude /dist --exclude /.superpowers --exclude /apps/menu-macos --exclude /.claude --exclude /bin --exclude /tainer --exclude /release.local.mk --exclude .env "$ROOT/" "$HOST:$REMOTE_DIR/"

echo "==> building on $HOST"
ssh $SSH_OPTS "$HOST" "cd $REMOTE_DIR && bash scripts/build-menu-linux.sh $(printf %q "$VERSION") dist/build/menu-linux"

echo "==> fetching binaries"
rm -rf "$OUT"
mkdir -p "$OUT"
rsync -az -e "ssh $SSH_OPTS" "$HOST:$REMOTE_DIR/dist/build/menu-linux/" "$OUT/"
find "$OUT" -name tainer-menu -type f -exec ls -l {} +
