"""Run every Go fuzz target for a fixed time each and write the result as JUnit XML.

Targets are found with `go test -list`. Each one runs on its own (Go allows one fuzz target
per run). A crash fails its test case and the failing input is left in testdata/fuzz/<Target>/
of its package, which `go test` replays as a regression test from then on. The XML records
how long each target really ran, not the time that was asked for.

Usage: python3 -I tools/ci/fuzz.py --fuzztime 30s --junit results/fuzz-junit.xml
"""
import argparse
import subprocess
import sys
import time
import xml.etree.ElementTree as ET
from pathlib import Path


def targets():
    out = subprocess.run(["go", "test", "-list", "^Fuzz", "./..."], check=True, capture_output=True, text=True).stdout
    found, pending = [], []
    for line in out.splitlines():
        if line.startswith("Fuzz"):
            pending.append(line.strip())
        elif line.startswith("ok"):
            pkg = line.split()[1]
            found += [(pkg, name) for name in pending]
            pending = []
    return found


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--fuzztime", required=True, help="time for each target, e.g. 30s or 50m")
    ap.add_argument("--junit", required=True)
    args = ap.parse_args()

    found = targets()
    if not found:
        print("FAIL: no fuzz targets found", file=sys.stderr)
        return 1
    suite = ET.Element("testsuite", name="fuzz", tests=str(len(found)))
    failures = 0
    for pkg, name in found:
        started = time.monotonic()
        res = subprocess.run(["go", "test", "-run=^$", f"-fuzz=^{name}$", f"-fuzztime={args.fuzztime}", pkg],
                             capture_output=True, text=True)
        took = time.monotonic() - started
        case = ET.SubElement(suite, "testcase", classname=pkg, name=name, time=f"{took:.1f}")
        print(f"{name}: {'ok' if res.returncode == 0 else 'FAIL'} after {took:.1f}s (asked for {args.fuzztime})")
        if res.returncode != 0:
            failures += 1
            tail = "\n".join((res.stdout + res.stderr).splitlines()[-40:])
            ET.SubElement(case, "failure", message=f"{name} failed after {took:.1f}s").text = tail
            print(tail, file=sys.stderr)
    suite.set("failures", str(failures))
    Path(args.junit).parent.mkdir(parents=True, exist_ok=True)
    ET.ElementTree(suite).write(args.junit, encoding="utf-8", xml_declaration=True)
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
