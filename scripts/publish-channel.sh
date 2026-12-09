#!/usr/bin/env bash
# Publish a built release to the channel repo (tainer-get): update latest.json
# and versions.txt there, commit "build: <version>", tag vX.Y.Z, push, then
# upload the pkg — and any Linux .deb from make linux-dist — as that release's
# assets. Deploying stays a deliberate step: scripts/promote vX.Y.Z in
# tainer-get moves the live tag and Enhance redeploys.
#
# --dry-run prints what would run instead of running it.
set -euo pipefail

dry=0
if [ "${1:-}" = "--dry-run" ]; then dry=1; shift; fi

VERSION="${1:?usage: publish-channel.sh [--dry-run] <version>}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CHANNEL="${CHANNEL_REPO:-$ROOT/../tainer-get}"
PKG="$ROOT/dist/releases/$VERSION/tainer-dist-$VERSION.pkg"
LATEST="$ROOT/dist/releases/latest.json"
KEEP=3   # versions kept on the channel: current + two back

[ -f "$PKG" ] || { echo "publish-channel: missing $PKG — run make release first" >&2; exit 1; }
DEBS=()
for deb in "$ROOT/dist/build/tainer_${VERSION}_"*.deb; do
    [ -f "$deb" ] && DEBS+=("$deb")
done
if [ "${#DEBS[@]}" -eq 0 ]; then
    echo "publish-channel: no Linux installers for $VERSION (run make linux-dist to include them)" >&2
fi
[ -d "$CHANNEL/.git" ] || { echo "publish-channel: no channel repo at $CHANNEL" >&2; exit 1; }
if [ -n "$(git -C "$CHANNEL" status --porcelain)" ]; then
    echo "publish-channel: $CHANNEL has uncommitted changes" >&2; exit 1
fi

read -r jver sha notes < <(python3 - "$LATEST" <<'EOF'
import json, sys
t = json.load(open(sys.argv[1]))["tainer"]
print(t["version"], t["sha256"], t["notes"])
EOF
)
if [ "$jver" != "$VERSION" ]; then
    echo "publish-channel: latest.json says $jver, not $VERSION — rebuild first" >&2; exit 1
fi
echo "$sha  $PKG" | shasum -a 256 -c - >/dev/null

if [ "$dry" = 1 ]; then
    echo "would publish $VERSION ($sha) to $CHANNEL and cyber5-io/tainer-get, keeping:"
    { echo "$VERSION $sha"; grep -v "^$VERSION " "$CHANNEL/versions.txt"; } | head -$KEEP
    echo "with assets: $PKG ${DEBS[*]:-}"
    exit 0
fi

cp "$LATEST" "$CHANNEL/latest.json"
{ echo "$VERSION $sha"; grep -v "^$VERSION " "$CHANNEL/versions.txt"; } | head -$KEEP > "$CHANNEL/versions.txt.new"
mv "$CHANNEL/versions.txt.new" "$CHANNEL/versions.txt"

git -C "$CHANNEL" add latest.json versions.txt
git -C "$CHANNEL" commit -m "build: $VERSION"
git -C "$CHANNEL" tag -a "v$VERSION" -m "tainer $VERSION"
git -C "$CHANNEL" push origin main "v$VERSION"

gh release create "v$VERSION" --repo cyber5-io/tainer-get --verify-tag \
    --title "tainer $VERSION" --notes "$notes" "$PKG" ${DEBS[@]+"${DEBS[@]}"}

echo "published $VERSION — deploy with: $CHANNEL/scripts/promote v$VERSION"
