#!/usr/bin/env python3
"""Compose the channel's latest.json.

usage: merge-latest.py <core-latest.json> <channel-latest.json> <version> [deb...]

Takes the freshly built latest.json (the Mac release) and the channel's
current one, and prints the merged document:

- with debs given, a fresh linux block: this version, the Mac notes, and
  one {url, sha256} per architecture, the url being the deb's spot on the
  tainer-get GitHub release;
- without debs, the channel's standing linux block is carried forward, so
  a Mac-only release never erases Linux's own latest.

The channel file may not exist yet; then there is nothing to carry.
"""

import hashlib
import json
import os
import re
import sys


def main() -> int:
    if len(sys.argv) < 4:
        print(__doc__.strip().splitlines()[2], file=sys.stderr)
        return 2
    core_path, channel_path, version, debs = (
        sys.argv[1],
        sys.argv[2],
        sys.argv[3],
        sys.argv[4:],
    )
    doc = json.load(open(core_path))

    if debs:
        linux = {
            "version": version,
            "notes": doc.get("tainer", {}).get("notes", ""),
        }
        for deb in debs:
            m = re.fullmatch(
                rf"tainer_{re.escape(version)}_(\w+)\.deb", os.path.basename(deb)
            )
            if not m:
                print(f"merge-latest: {deb} is not a {version} deb", file=sys.stderr)
                return 2
            with open(deb, "rb") as f:
                sha = hashlib.sha256(f.read()).hexdigest()
            linux[m.group(1)] = {
                "url": "https://github.com/cyber5-io/tainer-get/releases/download/"
                f"v{version}/{os.path.basename(deb)}",
                "sha256": sha,
            }
        doc["linux"] = linux
    elif os.path.exists(channel_path):
        old = json.load(open(channel_path))
        if "linux" in old:
            doc["linux"] = old["linux"]

    json.dump(doc, sys.stdout, indent=2)
    print()
    return 0


if __name__ == "__main__":
    sys.exit(main())
