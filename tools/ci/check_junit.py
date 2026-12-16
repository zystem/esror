"""Check a JUnit XML file: it must exist, parse, hold tests, and report no failures.

The exit code of the test run is the verdict; this checks the file as well, because a test
program that leaves the process early can end with code 0 and leave a file that is missing
or not closed. Usage: python3 -I tools/ci/check_junit.py results/junit.xml
"""
import sys
import xml.etree.ElementTree as ET
from pathlib import Path


def main(argv):
    if len(argv) != 2:
        print("usage: check_junit.py FILE", file=sys.stderr)
        return 2
    path = Path(argv[1])
    if not path.is_file():
        print(f"FAIL: {path} is missing", file=sys.stderr)
        return 1
    try:
        root = ET.parse(path).getroot()
    except ET.ParseError as err:
        print(f"FAIL: {path} is not closed or not XML: {err}", file=sys.stderr)
        return 1
    suites = [root] if root.tag == "testsuite" else list(root.iter("testsuite"))
    tests = sum(int(s.get("tests", 0)) for s in suites)
    failed = sum(int(s.get("failures", 0)) + int(s.get("errors", 0)) for s in suites)
    skipped = sum(int(s.get("skipped", 0)) for s in suites)
    print(f"{path}: tests={tests} failed={failed} skipped={skipped}")
    if tests == 0:
        print("FAIL: no tests ran", file=sys.stderr)
        return 1
    if skipped:
        print("FAIL: tests were skipped; a skipped test is a switched-off test", file=sys.stderr)
        return 1
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
