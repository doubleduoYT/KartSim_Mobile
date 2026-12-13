#!/usr/bin/env python3
"""Stage a locally built KartSim client for bundling into a local-only APK.

Copies (hard-links where possible) the files of an upstream `client/dist`
build into OUT/client/, resolving the symlinks that point into `mirror/`.
Resource packs under p3553/ are large (about 4.4 GiB in total, beyond what one
APK can hold), so only the packs named in --packs are bundled; everything
outside p3553/ is always bundled. Packs that are left out can be added later as
companion files in the app's external files/client directory, which the local
server layers over the APK.

Nothing staged here may be committed or redistributed (LIC-001). This script
contains no upstream content.

  stage_client.py --dist <upstream>/client/dist --packs packs.txt --out build/stage
"""
import argparse
import os
import shutil
import sys

PACK_DIR = "p3553"


def place(src, dst):
    os.makedirs(os.path.dirname(dst), exist_ok=True)
    if os.path.exists(dst):
        os.remove(dst)
    try:
        os.link(src, dst)
    except OSError:
        shutil.copy2(src, dst)


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--dist", required=True, help="upstream client/dist (may contain symlinks into mirror/)")
    ap.add_argument("--packs", help="file listing p3553 pack names to bundle, one per line; '*' bundles all")
    ap.add_argument("--out", required=True, help="staging directory; OUT/client is replaced")
    a = ap.parse_args()

    if not os.path.isfile(os.path.join(a.dist, "index.html")):
        sys.exit(f"{a.dist}: no index.html; build the client first")
    wanted = set()
    if a.packs:
        with open(a.packs, encoding="utf-8") as f:
            wanted = {line.strip() for line in f if line.strip() and not line.startswith("#")}
    take_all = "*" in wanted

    out = os.path.join(a.out, "client")
    shutil.rmtree(out, ignore_errors=True)
    files = size = 0
    missing = set(wanted) - {"*"}
    for root, dirs, names in os.walk(a.dist, followlinks=True):
        rel_root = os.path.relpath(root, a.dist)
        dirs[:] = sorted(d for d in dirs if not d.startswith("."))
        for name in sorted(names):
            rel = os.path.normpath(os.path.join(rel_root, name))
            if rel.split(os.sep)[0] == PACK_DIR and os.sep in rel:
                pack = rel.split(os.sep, 1)[1]
                if not take_all and pack not in wanted:
                    continue
                missing.discard(pack)
            src = os.path.realpath(os.path.join(root, name))
            if not os.path.isfile(src):
                continue
            with open(src, "rb") as f:
                if f.read(40).startswith(b"version https://git-lfs"):
                    sys.exit(f"{rel} is a Git LFS pointer; fetch the real file first")
            place(src, os.path.join(out, rel))
            files += 1
            size += os.path.getsize(src)
    if missing:
        sys.exit(f"packs not found in {a.dist}/{PACK_DIR}: {sorted(missing)[:10]}")
    print(f"staged {files} files, {size / 2**20:.0f} MiB into {out}")


if __name__ == "__main__":
    main()
