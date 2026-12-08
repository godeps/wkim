#!/usr/bin/env python3
"""Verify that the pinned WuKongIM upstream and all WKim patches reproduce the committed source.

Read-only against this repository. Build a temporary independent checkout and
compare source file SHA-256 digests, not only a successful git apply exit code.
Usage: python3 scripts/verify-replay.py /path/to/official/WuKongIM@pinned-commit
"""
from __future__ import annotations

import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]
PARTS = ("internal", "pkg")
FILES = ("upstream-files.json", "assistant-gateway.patch", "windows-portability.patch",
         "upstream-followups.patch", "server.go", "go.mod", "go.sum")


def inventory(root: Path) -> dict[str, str]:
    output = {}
    for directory in PARTS:
        for path in (root / directory).rglob("*"):
            if path.is_file():
                relative = path.relative_to(root).as_posix()
                output[relative] = hashlib.sha256(path.read_bytes()).hexdigest()
    return output


def main() -> int:
    if len(sys.argv) != 2:
        print("Usage: verify-replay.py /path/to/pinned/WuKongIM", file=sys.stderr)
        return 2
    upstream = Path(sys.argv[1]).resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="wkim-patch-replay-") as tmp:
        scratch = Path(tmp)
        (scratch / "scripts").mkdir()
        for name in FILES:
            shutil.copy2(ROOT / name, scratch / name)
        shutil.copy2(ROOT / "scripts/sync-wukongim.py", scratch / "scripts/sync-wukongim.py")
        subprocess.run(["git", "init", "-q", "-b", "main"], cwd=scratch, check=True)
        result = subprocess.run([sys.executable, "scripts/sync-wukongim.py", str(upstream)],
                                cwd=scratch, text=True, capture_output=True)
        if result.returncode:
            print("Source replay failed: " + result.stderr[-1200:], file=sys.stderr)
            return 1
        reference = inventory(ROOT)
        rebuilt = inventory(scratch)
        names = sorted(set(reference) | set(rebuilt))
        diff = [p for p in names if reference.get(p) != rebuilt.get(p)]
        if diff:
            print("Source replay mismatch: " + ", ".join(diff[:12]), file=sys.stderr)
            return 1
        manifest = json.loads((scratch / "upstream-files.json").read_text())
        print(f"PASS: {len(reference)} independent WuKongIM source/asset files, "
              f"{len(manifest)} pristine upstream files, all three ordered patch sets "
              f"reproduce exactly (SHA-256).")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
