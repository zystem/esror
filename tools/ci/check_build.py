"""Check that the release build is repeatable and the tree is clean.

Builds ./cmd/esror twice for each architecture with the one command line that every build
of the program uses, and compares the SHA-256 of the two files. Also checks that
`git status` is empty (nothing written into the tree) and that the built program prints the
commit it was given. Usage: python3 -I tools/ci/check_build.py
"""
import hashlib
import os
import subprocess
import sys
import tempfile
from pathlib import Path

ARCHES = ("amd64", "arm64")


def run(args, **kw):
    return subprocess.run(args, check=True, capture_output=True, text=True, **kw).stdout


def build(out: Path, arch: str, version: str, commit: str):
    env = dict(os.environ, CGO_ENABLED="0", GOOS="linux", GOARCH=arch)
    flags = f"-s -w -X main.version={version} -X main.commit={commit}"
    run(["go", "build", "-trimpath", "-buildvcs=false", f"-ldflags={flags}", "-o", str(out), "./cmd/esror"], env=env)
    return hashlib.sha256(out.read_bytes()).hexdigest()


def main():
    commit = run(["git", "rev-parse", "HEAD"]).strip()
    dirty = run(["git", "status", "--porcelain", "--untracked-files=all"])
    if dirty:
        print("FAIL: the tree is not clean:\n" + dirty, file=sys.stderr)
        return 1
    ok = True
    with tempfile.TemporaryDirectory() as tmp:
        for arch in ARCHES:
            a = build(Path(tmp) / f"esror-{arch}-1", arch, "ci", commit)
            b = build(Path(tmp) / f"esror-{arch}-2", arch, "ci", commit)
            print(f"{arch}: {a}\n{arch}: {b}")
            if a != b:
                print(f"FAIL: two builds for {arch} differ", file=sys.stderr)
                ok = False
        out = run([str(Path(tmp) / "esror-amd64-1"), "version"]).strip()
        print(out)
        if commit not in out:
            print("FAIL: the program does not print the commit it was built from", file=sys.stderr)
            ok = False
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
