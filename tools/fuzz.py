"""The one entry point for fuzzing: every runner (GitHub on a pull request, Buildbot, later CiNim) calls this.

    python3 -I tools/fuzz.py --seconds N --corpus DIR --crashes DIR [--cache DIR] --junit FILE

What it does (Go: `go test -fuzz` for each FuzzXxx, the Go version is the one in go.mod):
- finds the targets with `go test -list`, and divides N seconds among them equally;
- DIR/<Target>/ is the corpus of a target and outlives the run. When it is empty, the seed corpus of the
  repository (<package>/testdata/fuzz/<Target>/) is copied in. DIR holds the corpus only, never a build cache;
  the corpus of a target is copied into its fuzz folder ($GOCACHE/fuzz/<package>/<Target>) before the run and
  back after it;
- --cache DIR (the runner's folder, it outlives the run but may be wiped at any time): GOCACHE is DIR/gocache and
  GOMODCACHE is DIR/gomod, so the build is not cold in every run. Without --cache, GOCACHE is a temporary folder
  removed at the end (the short run on a pull request). Modules are fetched by their pinned versions
  (`go mod download`, only when go.sum exists) before the fuzzing; during it GOPROXY=off; Go's fuzzer keeps only inputs that reach new
  code, so there is no separate merge step (libFuzzer's -merge=1 has no Go counterpart);
- the crashes already saved in CRASHES/<Target>/ are replayed first, as regression tests; a crash that
  is found now is moved out of the repository's testdata into CRASHES/<Target>/, so the tree stays clean;
- the JUnit file has one case for each target, with the properties seconds_requested, seconds_measured,
  execs and corpus_files. A crash is a failure; a target that did not run is an error;
- exit 0 only when no target failed and each one ran at least 90 % of its seconds.

No network while fuzzing (GOPROXY=off: the Go version of go.mod must be there already), no token. Nothing is kept outside DIR, CRASHES and FILE
(the temporary Go cache is removed at the end). `execs` and the measured seconds are read from the last progress line of the Go fuzzer
(`elapsed: Ns, execs: N`, the only place where it reports them; the build is not counted). 0 execs
means that no such line was printed, and then the wall time of the run is the measured time.
The check of vm.mmap_rnd_bits is not here: it is for AddressSanitizer builds and Go fuzzing has none.
"""
import argparse
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
import xml.etree.ElementTree as ET
from pathlib import Path

MIN_SHARE = 0.9
EXECS = re.compile(r"execs: (\d+)")
# Go prints a duration: "57s", "7m57s", "1h2m3s".
ELAPSED = re.compile(r"elapsed: (?:(\d+)h)?(?:(\d+)m)?(\d+)s")


def targets(root, env):
    res = subprocess.run(["go", "test", "-list", "^Fuzz", "./..."], capture_output=True, text=True, cwd=root, env=env)
    if res.returncode != 0:
        raise SystemExit(f"FAIL: go test -list failed:\n{res.stdout}{res.stderr}")
    out = res.stdout
    found, pending = [], []
    for line in out.splitlines():
        if line.startswith("Fuzz"):
            pending.append(line.strip())
        elif line.startswith("ok"):
            found += [(line.split()[1], name) for name in pending]
            pending = []
    return found


def divide(seconds, count):
    """Seconds for each of `count` targets; the last one takes the remainder, none gets less than 1."""
    if count < 1 or seconds < count:
        raise ValueError(f"{seconds} seconds cannot be divided among {count} targets")
    each = seconds // count
    return [each] * (count - 1) + [seconds - each * (count - 1)]


def last_execs(text):
    found = EXECS.findall(text)
    return int(found[-1]) if found else 0


def last_elapsed(text, fallback):
    """The fuzzer's own clock from its last progress line (it leaves out the build); else the wall time."""
    found = ELAPSED.findall(text)
    if not found:
        return fallback
    h, m, sec = found[-1]
    return float(int(h or 0) * 3600 + int(m or 0) * 60 + int(sec))


def files_of(folder):
    return sorted(p for p in folder.iterdir() if p.is_file()) if folder.is_dir() else []


def seed_if_empty(corpus_dir, seed_dir):
    """Copy the repository's seeds into an empty corpus folder; return how many were copied."""
    corpus_dir.mkdir(parents=True, exist_ok=True)
    if files_of(corpus_dir):
        return 0
    seeds = files_of(seed_dir)
    for f in seeds:
        shutil.copy2(f, corpus_dir / f.name)
    return len(seeds)


def sync(src, dst):
    """Copy the files of src into dst (made if missing); an existing file of the same name is the same input."""
    dst.mkdir(parents=True, exist_ok=True)
    for f in files_of(src):
        if not (dst / f.name).exists():
            shutil.copy2(f, dst / f.name)


def remove_empty(folders):
    """Remove the folders (deepest first) that this run made and that are empty again."""
    for d in folders:
        try:
            d.rmdir()
        except OSError:
            pass


def result_case(suite, pkg, name, wanted, took, execs, corpus_files, problem, kind):
    case = ET.SubElement(suite, "testcase", classname=pkg, name=name, time=f"{took:.1f}")
    props = ET.SubElement(case, "properties")
    for k, v in (("seconds_requested", wanted), ("seconds_measured", f"{took:.1f}"), ("execs", execs),
                 ("corpus_files", corpus_files)):
        ET.SubElement(props, "property", name=k, value=str(v))
    if problem:
        ET.SubElement(case, kind, message=problem.splitlines()[0][:200]).text = problem
    return case


def run_target(root, env, pkg, name, wanted, corpus, crashes, gocache):
    """Fuzz one target. Returns (took, execs, corpus_files, problem, kind); problem is None on success."""
    pkgdir = root / pkg.removeprefix(modpath(root)).lstrip("/")
    seed_dir = pkgdir / "testdata" / "fuzz" / name
    corpus_dir, crash_dir = corpus / name, crashes / name
    seed_if_empty(corpus_dir, seed_dir)
    cache_dir = gocache / "fuzz" / pkg / name
    sync(corpus_dir, cache_dir)

    # 1. replay the saved crashes and the repository's own regression inputs (go test does that without -fuzz)
    before = {p.name for p in files_of(seed_dir)}
    made = [d for d in (seed_dir, seed_dir.parent, seed_dir.parent.parent) if not d.exists()]  # to clean up
    added = []
    for f in files_of(crash_dir):
        seed_dir.mkdir(parents=True, exist_ok=True)
        if not (seed_dir / f.name).exists():
            shutil.copy2(f, seed_dir / f.name)
            added.append(seed_dir / f.name)
    try:
        replay = subprocess.run(["go", "test", f"-run=^{name}$", pkg], capture_output=True, text=True, cwd=root, env=env)
    finally:
        for f in added:
            f.unlink(missing_ok=True)
        remove_empty(made)
    if replay.returncode != 0:
        tail = "\n".join((replay.stdout + replay.stderr).splitlines()[-40:])
        return 0.0, 0, len(files_of(corpus_dir)), f"{name}: a saved input fails when replayed\n{tail}", "failure"

    # 2. fuzz
    started = time.monotonic()
    res = subprocess.run(["go", "test", "-run=^$", f"-fuzz=^{name}$", f"-fuzztime={wanted}s", pkg],
                         capture_output=True, text=True, cwd=root, env=env)
    out = res.stdout + res.stderr
    took = last_elapsed(out, time.monotonic() - started)
    sync(cache_dir, corpus_dir)  # the grown corpus goes back, also when the run found a crash

    # a crash that Go wrote into the repository's testdata goes to the crashes folder instead
    for f in files_of(seed_dir):
        if f.name not in before and f not in added:
            crash_dir.mkdir(parents=True, exist_ok=True)
            shutil.move(f, crash_dir / f.name)
    remove_empty(made)
    corpus_files = len(files_of(corpus_dir))
    execs = last_execs(out)
    if res.returncode != 0:
        tail = "\n".join(out.splitlines()[-40:])
        return took, execs, corpus_files, f"{name} failed after {took:.1f}s\n{tail}", "failure"
    if took < MIN_SHARE * wanted:
        return took, execs, corpus_files, f"{name} ran {took:.1f}s of the {wanted}s asked for (less than 90 %)", "failure"
    return took, execs, corpus_files, None, None


def modpath(root):
    for line in (root / "go.mod").read_text().splitlines():
        if line.startswith("module "):
            return line.split()[1]
    raise SystemExit("go.mod has no module line")


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    ap.add_argument("--seconds", type=int, required=True, help="seconds for all targets together")
    ap.add_argument("--corpus", required=True, help="folder that outlives the run: DIR/<Target>/")
    ap.add_argument("--crashes", required=True, help="folder for the failing inputs: DIR/<Target>/")
    ap.add_argument("--cache", help="a folder that outlives the run but may be wiped: the Go build and module caches")
    ap.add_argument("--junit", required=True, help="the result as JUnit XML")
    args = ap.parse_args(argv)

    root = Path(__file__).resolve().parent.parent
    corpus, crashes = Path(args.corpus).resolve(), Path(args.crashes).resolve()
    corpus.mkdir(parents=True, exist_ok=True)
    crashes.mkdir(parents=True, exist_ok=True)

    suite = ET.Element("testsuite", name="fuzz")
    failures = 0
    with tempfile.TemporaryDirectory(prefix="fuzz-gocache-") as tmp:  # used only without --cache
        if args.cache:
            gocache = Path(args.cache).resolve() / "gocache"
            gomod = Path(args.cache).resolve() / "gomod"
            gocache.mkdir(parents=True, exist_ok=True)
            gomod.mkdir(parents=True, exist_ok=True)
        else:
            gocache, gomod = Path(tmp), None
        env = dict(os.environ, GOCACHE=str(gocache), GOFLAGS="-mod=readonly")
        if gomod:
            env["GOMODCACHE"] = str(gomod)
        if (root / "go.sum").is_file():  # the pinned versions are fetched now, never during the fuzzing
            subprocess.run(["go", "mod", "download"], check=True, cwd=root, env=env)
        env["GOPROXY"] = "off"
        found = targets(root, env)
        if not found:
            print("FAIL: no fuzz targets found", file=sys.stderr)
            return 1
        plan = divide(args.seconds, len(found))
        for (pkg, name), wanted in zip(found, plan):
            took, execs, nfiles, problem, kind = run_target(root, env, pkg, name, wanted, corpus, crashes, gocache)
            result_case(suite, pkg, name, wanted, took, execs, nfiles, problem, kind or "failure")
            failures += problem is not None
            print(f"{name}: {'ok' if problem is None else 'FAIL'} {took:.1f}s of {wanted}s, execs={execs}, corpus={nfiles}")
            if problem:
                print(problem, file=sys.stderr)
    suite.set("tests", str(len(found)))
    suite.set("failures", str(failures))
    suite.set("errors", "0")
    Path(args.junit).parent.mkdir(parents=True, exist_ok=True)
    ET.ElementTree(suite).write(args.junit, encoding="utf-8", xml_declaration=True)
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
