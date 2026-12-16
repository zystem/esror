"""Check the container image: it prints the commit it was built from, runs as a user that is
not root, and holds the same program, byte for byte, as a build on the host with the one
command line that every build uses (tools/ci/check_build.py).

Build the image first: docker build -t esror:ci --build-arg COMMIT=$(git rev-parse HEAD) .
Usage: python3 -I tools/ci/check_image.py esror:ci
"""
import hashlib
import json
import os
import subprocess
import sys
import tempfile
from pathlib import Path


def run(args, **kw):
    return subprocess.run(args, check=True, capture_output=True, text=True, **kw).stdout


def main(argv):
    if len(argv) != 2:
        print("usage: check_image.py IMAGE", file=sys.stderr)
        return 2
    image = argv[1]
    commit = run(["git", "rev-parse", "HEAD"]).strip()
    ok = True

    out = run(["docker", "run", "--rm", image, "version"]).strip()
    print(out)
    if commit not in out:
        print("FAIL: the program in the image does not print the commit it was built from", file=sys.stderr)
        ok = False

    cfg = json.loads(run(["docker", "image", "inspect", image]))[0]["Config"]
    user = cfg.get("User", "")
    print(f"user: {user!r}")
    if user in ("", "0", "root") or user.startswith("0:"):
        print("FAIL: the image runs as root", file=sys.stderr)
        ok = False

    with tempfile.TemporaryDirectory() as tmp:
        host = Path(tmp) / "esror-host"
        env = dict(os.environ, CGO_ENABLED="0", GOOS="linux", GOARCH="amd64")
        flags = f"-s -w -X main.version=dev -X main.commit={commit}"
        run(["go", "build", "-trimpath", "-buildvcs=false", f"-ldflags={flags}", "-o", str(host), "./cmd/esror"], env=env)
        cid = run(["docker", "create", image]).strip()
        try:
            inimg = Path(tmp) / "esror-image"
            run(["docker", "cp", f"{cid}:/esror", str(inimg)])
        finally:
            run(["docker", "rm", cid])
        a = hashlib.sha256(host.read_bytes()).hexdigest()
        b = hashlib.sha256(inimg.read_bytes()).hexdigest()
        print(f"host:  {a}\nimage: {b}")
        if a != b:
            print("FAIL: the program in the image is not the program of the host build", file=sys.stderr)
            ok = False
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv))
