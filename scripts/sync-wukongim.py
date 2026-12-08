#!/usr/bin/env python3
"""Import the production dependency closure of the pinned WuKongIM release.

Usage: python3 scripts/sync-wukongim.py /path/to/clean/upstream/checkout
"""
import json
import re
import shlex
import shutil
import subprocess
import sys
from pathlib import Path

COMMIT = "4b68a2092ee347ab24a0df7ba5557e2e7d78dd7f"
UPSTREAM = "github.com/WuKongIM/WuKongIM"
LOCAL = "github.com/godeps/wkim"
TARGET = Path(__file__).resolve().parents[1]
PATCHES = ("assistant-gateway.patch", "windows-portability.patch", "upstream-followups.patch")
SRC = Path(sys.argv[1]).resolve()
if subprocess.check_output(["git", "-C", str(SRC), "rev-parse", "HEAD"], text=True).strip() != COMMIT:
    sys.exit("expected clean WuKongIM checkout at " + COMMIT)
if subprocess.check_output(["git", "-C", str(SRC), "status", "--porcelain", "--untracked-files=no"]):
    sys.exit("upstream contains modified files")

def rewrite_imports(source):
    # Protobuf descriptors (and strings persisted on disk) may contain upstream package
    # paths with encoded byte lengths. Rewrite Go import declarations only.
    declaration = re.compile(r'(?ms)^import[ \t]+(?:\(.*?^\)|[^\n]+)')
    result = declaration.sub(lambda m: m.group().replace(
        '"' + UPSTREAM + '/', '"' + LOCAL + '/'), source)
    if source != result:
        result = re.sub(r'(?m)^package ', '// Modified for wkim: relocated pinned WuKongIM Go imports.\npackage ', result, count=1)
    return result


def save(path, replaced=False):
    rel = path.relative_to(SRC)
    dest = TARGET / rel
    dest.parent.mkdir(parents=True, exist_ok=True)
    if replaced:
        dest.write_text(rewrite_imports(path.read_text()))
    else:
        shutil.copyfile(path, dest)
    return rel.as_posix()

# Match module-qualified imports. Traverse all platform alternatives.
internal = re.compile(r'"' + re.escape(UPSTREAM) + r'/([\w./-]+)"')
roots = {"internal/app", "internal/config", "pkg/dataformat"}
visited = set()
files = set()
while roots:
    name = roots.pop()
    if name in visited:
        continue
    visited.add(name)
    pkg = SRC / name
    if not pkg.is_dir():
        sys.exit("missing imported upstream directory: " + name)
    for path in sorted(pkg.iterdir()):
        if not path.is_file() or path.name.endswith("_test.go"):
            continue
        if path.suffix in (".s", ".h", ".c", ".cc", ".S", ".syso"):
            files.add(save(path))
        if path.suffix != ".go":
            continue
        body = path.read_text()
        roots.update(internal.findall(body))
        files.add(save(path, replaced=True))
        for declaration in re.findall(r'(?m)^//go:embed\s+(.+)$', body):
            for pattern in shlex.split(declaration):
                include_hidden = pattern.startswith("all:")
                for match in pkg.glob(pattern.removeprefix("all:")):
                    matched = match.rglob("*") if match.is_dir() else [match]
                    for asset in matched:
                        parts = asset.relative_to(pkg).parts
                        if asset.is_file() and (include_hidden or not any(p.startswith((".", "_")) for p in parts)):
                            files.add(save(asset))
for name in ("LICENSE", "NOTICE"):
    if (SRC / name).is_file():
        files.add(save(SRC / name))
manifest = TARGET / "upstream-files.json"
if manifest.exists():
    for obsolete in set(json.loads(manifest.read_text())) - files:
        (TARGET / obsolete).unlink(missing_ok=True)
repo = TARGET
for name in PATCHES:
    patch = ["git", "apply", "--no-index", str(TARGET / name)]
    summary = subprocess.check_output(patch + ["--summary"], cwd=repo, text=True)
    for added in re.findall(r"(?m)^ create mode [0-7]+ (.+)$", summary):
        rel = Path(added).relative_to(TARGET.relative_to(repo))
        if ".." in rel.parts:
            sys.exit("patch creates an unsafe path: " + added)
        if rel.as_posix() not in files:
            # A previous sync may have left this patch-created file in place.
            (TARGET / rel).unlink(missing_ok=True)
    subprocess.run(patch, cwd=repo, check=True)
manifest.write_text(json.dumps(sorted(files), indent=2) + "\n")
print(f"Copied {len(files)} files in {len(visited)} upstream packages at {COMMIT}.")
