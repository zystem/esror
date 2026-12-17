"""Build and publish a release of esror.

  release.py build  --dist DIR [--tag vX.Y.Z] [--dry-run]
  release.py finish --dist DIR --tag vX.Y.Z --bundle-files FILE --bundle-image FILE --bundle-chart FILE
                    --image-digest sha256:... --chart-digest sha256:...

`build` checks that the tree is clean and that the tag, Chart.yaml version and appVersion agree; builds the
archives for linux/amd64 and linux/arm64 with the one command line that every build of esror uses; builds
the image for both architectures and checks that the program in it is, byte for byte, the program in the
archive; and (without --dry-run) pushes the image and the chart to ghcr.io. `finish` verifies the signed
provenance of every file and of the image and the chart, and creates the GitHub release.

Secrets are read from the environment (GH_TOKEN, GITHUB_ACTOR) and given to docker and helm on standard
input, never as an argument. Everything is written to --dist, which must be outside the tree.
"""
import argparse
import gzip
import hashlib
import io
import json
import os
import re
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path

REPO = "zystem/esror"
IMAGE = "ghcr.io/zystem/esror"
CHART_REPO = "oci://ghcr.io/zystem/charts"
CHART_REF = "ghcr.io/zystem/charts/esror"
ARCHES = ("amd64", "arm64")
BUILDKIT = "moby/buildkit:v0.35.2@sha256:806a47f64ca083ba5729962932a9a5221cce2caf09948e20e671161835091f0c"
SEMVER = re.compile(r"^v(\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?)$")
DIGEST = re.compile(r"^sha256:[0-9a-f]{64}$")


class Fail(Exception):
    pass


def run(args, *, stdin=None, env=None, cwd=None, both=False):
    """Run a program; return its standard output (with both=True, its output and its error output)."""
    r = subprocess.run(args, input=stdin, env=env, cwd=cwd, capture_output=True, text=True)
    if r.returncode != 0:
        raise Fail(f"{' '.join(map(str, args[:3]))} failed ({r.returncode}):\n{(r.stdout + r.stderr)[-2000:]}")
    return r.stdout + r.stderr if both else r.stdout


def push_digest(text: str) -> str:
    """The digest that `helm push` prints ("Digest: sha256:..."); helm writes it to the error output."""
    m = re.search(r"^Digest:\s*(sha256:[0-9a-f]{64})\s*$", text, re.M)
    if not m:
        raise Fail("helm push did not print a digest:\n" + text)
    return m.group(1)


def sha256(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def version_of(tag: str) -> str:
    m = SEMVER.match(tag)
    if not m:
        raise Fail(f"tag {tag!r} is not vMAJOR.MINOR.PATCH")
    return m.group(1)


def chart_versions(chart_yaml: str) -> tuple[str, str]:
    """Return (version, appVersion) of a Chart.yaml; both are required."""
    v = re.search(r'^version:\s*"?([^"\s]+)"?\s*$', chart_yaml, re.M)
    a = re.search(r'^appVersion:\s*"?([^"\s]+)"?\s*$', chart_yaml, re.M)
    if not v or not a:
        raise Fail("Chart.yaml has no version or appVersion")
    return v.group(1), a.group(1)


def check_tree():
    dirty = run(["git", "status", "--porcelain", "--untracked-files=all"])
    if dirty:
        raise Fail("the tree is not clean:\n" + dirty)


def tar_gz(files: dict[str, tuple[bytes, int]], mtime: int) -> bytes:
    """A tar.gz that depends only on its input: sorted names, fixed owner and times, no gzip time."""
    raw = io.BytesIO()
    with tarfile.open(fileobj=raw, mode="w", format=tarfile.PAX_FORMAT) as tf:
        for name in sorted(files):
            data, mode = files[name]
            ti = tarfile.TarInfo(name)
            ti.size, ti.mode, ti.mtime = len(data), mode, mtime
            ti.uid = ti.gid = 0
            ti.uname = ti.gname = ""
            tf.addfile(ti, io.BytesIO(data))
    out = io.BytesIO()
    with gzip.GzipFile(fileobj=out, mode="wb", mtime=0, filename="") as gz:
        gz.write(raw.getvalue())
    return out.getvalue()


def build_binary(out: Path, arch: str, version: str, commit: str):
    env = dict(os.environ, CGO_ENABLED="0", GOOS="linux", GOARCH=arch)
    flags = f"-s -w -X main.version={version} -X main.commit={commit}"
    run(["go", "build", "-trimpath", "-buildvcs=false", f"-ldflags={flags}", "-o", str(out), "./cmd/esror"], env=env)


def docker_login(registry: str, tool: list[str]):
    token, actor = os.environ.get("GH_TOKEN"), os.environ.get("GITHUB_ACTOR")
    if not token or not actor:
        raise Fail("GH_TOKEN and GITHUB_ACTOR are needed to push")
    run(tool + ["login", registry, "-u", actor, "--password-stdin"], stdin=token)


def cmd_build(a) -> int:
    check_tree()
    dist = Path(a.dist).resolve()
    top = Path(run(["git", "rev-parse", "--show-toplevel"]).strip()).resolve()
    if dist == top or top in dist.parents:
        raise Fail("--dist must be outside the tree")
    dist.mkdir(parents=True, exist_ok=True)

    chart_v, chart_app = chart_versions(Path("charts/esror/Chart.yaml").read_text())
    tag = a.tag or (f"v{chart_app}" if a.dry_run else None)
    if not tag:
        raise Fail("--tag is required")
    version = version_of(tag)
    if chart_v != version or chart_app != version:
        raise Fail(f"tag says {version}, Chart.yaml says version {chart_v} and appVersion {chart_app}: change Chart.yaml first")

    commit = run(["git", "rev-parse", "HEAD"]).strip()
    mtime = int(run(["git", "show", "-s", "--format=%ct", "HEAD"]).strip())
    license_ = Path("LICENSE").read_bytes()

    work = Path(tempfile.mkdtemp(prefix="esror-release-"))
    hashes = {}
    for arch in ARCHES:
        binary = work / f"esror-{arch}"
        build_binary(binary, arch, version, commit)
        hashes[arch] = sha256(binary)
        data = tar_gz({"esror": (binary.read_bytes(), 0o755), "LICENSE": (license_, 0o644)}, mtime)
        (dist / f"esror_{version}_linux_{arch}.tar.gz").write_bytes(data)
    print("host build:", json.dumps(hashes))

    # The image is built by the Dockerfile; the program in it must be the program in the archive.
    builder = "esror-release"
    run(["docker", "buildx", "create", "--name", builder, "--driver", "docker-container",
         "--driver-opt", f"image={BUILDKIT}", "--use"])
    try:
        args = ["--platform", ",".join(f"linux/{x}" for x in ARCHES),
                "--build-arg", f"VERSION={version}", "--build-arg", f"COMMIT={commit}"]
        exported = work / "image-bin"
        run(["docker", "buildx", "build", "--builder", builder, "--target", "bin", *args,
             "--output", f"type=local,dest={exported}", "."])
        for arch in ARCHES:
            got = sha256(exported / f"linux_{arch}" / "esror")
            print(f"image {arch}: {got}")
            if got != hashes[arch]:
                raise Fail(f"the program in the image for {arch} is not the program in the archive")

        image_digest = chart_digest = ""
        if not a.dry_run:
            docker_login("ghcr.io", ["docker"])
            meta = work / "image-meta.json"
            run(["docker", "buildx", "build", "--builder", builder, *args, "--provenance=false", "--sbom=false",
                 "-t", f"{IMAGE}:{version}", "--push", "--metadata-file", str(meta), "."])
            image_digest = json.loads(meta.read_text())["containerimage.digest"]
            if not DIGEST.match(image_digest):
                raise Fail(f"bad image digest {image_digest!r}")
    finally:
        subprocess.run(["docker", "buildx", "rm", "-f", builder], capture_output=True)

    run(["helm", "package", "charts/esror", "--version", version, "--app-version", version, "-d", str(dist)])
    if not a.dry_run:
        docker_login("ghcr.io", ["helm", "registry"])
        out = run(["helm", "push", str(dist / f"esror-{version}.tgz"), CHART_REPO], both=True)
        chart_digest = push_digest(out)

    files = sorted(p for p in dist.iterdir() if p.suffix in (".gz", ".tgz"))
    (dist / "SHA256SUMS").write_text("".join(f"{sha256(p)}  {p.name}\n" for p in files))
    print("dist:", [p.name for p in files])

    gh_out = os.environ.get("GITHUB_OUTPUT")
    if gh_out:
        with open(gh_out, "a") as fh:
            fh.write(f"version={version}\nimage_digest={image_digest}\nchart_digest={chart_digest}\n")
    return 0


def gh_verify(subject: str):
    run(["gh", "attestation", "verify", subject, "--repo", REPO,
         "--signer-workflow", f"{REPO}/.github/workflows/release.yml"])
    print("verified:", subject)


def cmd_finish(a) -> int:
    version = version_of(a.tag)
    dist = Path(a.dist)
    for digest in (a.image_digest, a.chart_digest):
        if not DIGEST.match(digest):
            raise Fail(f"bad digest {digest!r}")
    for src, name in ((a.bundle_files, "files"), (a.bundle_image, "image"), (a.bundle_chart, "chart")):
        (dist / f"esror_{version}_{name}.intoto.jsonl").write_bytes(Path(src).read_bytes())

    files = sorted(p for p in dist.iterdir() if p.suffix in (".gz", ".tgz"))
    for p in files:
        gh_verify(str(p))
    gh_verify(f"oci://{IMAGE}@{a.image_digest}")
    gh_verify(f"oci://{CHART_REF}@{a.chart_digest}")

    notes = dist / "NOTES.md"
    notes.write_text(
        f"esror {version}\n\n"
        f"Image: `{IMAGE}@{a.image_digest}`\nChart: `{CHART_REF}@{a.chart_digest}` (`helm install esror oci://{CHART_REF} --version {version}`)\n\n"
        "Verify a file or the image (signed build provenance, SLSA Build L2; L3 is not claimed):\n\n"
        f"```\ngh attestation verify esror_{version}_linux_amd64.tar.gz --repo {REPO}\n"
        f"gh attestation verify oci://{IMAGE}@{a.image_digest} --repo {REPO}\n```\n\n"
        "SHA-256 of the files is in `SHA256SUMS`. The program in the image is, byte for byte, the program in the archive of the same architecture.\n")
    assets = [str(p) for p in sorted(dist.iterdir()) if p.name != "NOTES.md"]
    run(["gh", "release", "create", a.tag, *assets, "--repo", REPO, "--verify-tag",
         "--title", f"esror {version}", "--notes-file", str(notes)])
    print("release created:", a.tag)
    return 0


def main(argv) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    b = sub.add_parser("build")
    b.add_argument("--dist", required=True)
    b.add_argument("--tag")
    b.add_argument("--dry-run", action="store_true")
    f = sub.add_parser("finish")
    for name in ("dist", "tag", "bundle-files", "bundle-image", "bundle-chart", "image-digest", "chart-digest"):
        f.add_argument(f"--{name}", required=True)
    a = ap.parse_args(argv[1:])
    try:
        return {"build": cmd_build, "finish": cmd_finish}[a.cmd](a)
    except Fail as err:
        print(f"FAIL: {err}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv))
