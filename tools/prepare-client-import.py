#!/usr/bin/env python3
"""Write the integrity manifest used by the Android import screen."""
import argparse
import hashlib
import os
from pathlib import Path

MANIFEST = "KARTSIM-SHA256SUMS"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("dist", type=Path, help="local same-origin KartSim client/dist")
    args = parser.parse_args()
    dist = args.dist.resolve()
    for path in ("index.html", "__p3553/resources", "__p3553/archive-index"):
        if not (dist / path).is_file():
            parser.error(f"missing {path} under {dist}")
    lines = []
    visited = set()

    def record_walk_error(error):
        raise error

    for root, dirs, names in os.walk(dist, followlinks=True, onerror=record_walk_error):
        directory = Path(root).resolve()
        if directory in visited:
            parser.error(f"repeated directory or symlink loop at {root}")
        visited.add(directory)
        dirs.sort()
        for name in sorted(names):
            path = Path(root) / name
            relative = path.relative_to(dist).as_posix()
            if relative == MANIFEST:
                continue
            if not path.is_file() or any(ord(c) < 32 or ord(c) == 127 or c == "\\" for c in relative):
                parser.error(f"unsupported file {relative}")
            with path.open("rb") as stream:
                if stream.read(40).startswith(b"version https://git-lfs"):
                    parser.error(f"Git LFS pointer found at {relative}")
                stream.seek(0)
                checksum = hashlib.file_digest(stream, "sha256").hexdigest()
            lines.append(f"{checksum}  {relative}\n")
    target = dist / MANIFEST
    if target.is_symlink():
        parser.error(f"refusing to replace symlink {target}")
    target.write_text("".join(lines), encoding="utf-8", newline="\n")
    print(f"Wrote {len(lines)} checksums to {target}")


if __name__ == "__main__":
    main()
