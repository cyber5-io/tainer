#!/usr/bin/env bash
# Builds the Linux tray app on a Linux box over ssh and pulls the binaries
# back to dist/build/menu-linux/<arch>/tainer-menu.
# Usage: scripts/menu-linux-remote.sh <version>
# Host: TAINER_LINUX_BUILDER (default lenineto@10.0.4.226).
set -euo pipefail

VERSION="${1:?usage: menu-linux-remote.sh <version>}"
HOST="${TAINER_LINUX_BUILDER:-lenineto@10.0.4.226}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
REMOTE_DIR=".cache/tainer-build/src"
SSH_OPTS="-o BatchMode=yes -o ConnectTimeout=10"
OUT="$ROOT/dist/build/menu-linux"

echo "==> syncing to $HOST"
rsync -az --delete -e "ssh $SSH_OPTS" --exclude .git --exclude .worktrees --exclude dist --exclude .superpowers --exclude apps/menu-macos "$ROOT/" "$HOST:$REMOTE_DIR/"

echo "==> building on $HOST"
ssh $SSH_OPTS "$HOST" "cd $REMOTE_DIR && rm -rf dist/build/menu-linux && bash scripts/build-menu-linux.sh $VERSION dist/build/menu-linux"

echo "==> fetching binaries"
mkdir -p "$OUT"
rsync -az -e "ssh $SSH_OPTS" "$HOST:$REMOTE_DIR/dist/build/menu-linux/" "$OUT/"
find "$OUT" -name tainer-menu -type f -exec ls -l {} +
