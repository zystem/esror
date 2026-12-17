"""Run the unittest tests under a folder and write the result as JUnit XML.

The exit code is the verdict; the XML is written too, so that whatever reads the result reads it from
a file and not from console text. Usage: python3 -I tools/ci/pytests.py tools/release results/py-junit.xml
"""
import sys
import time
import unittest
import xml.etree.ElementTree as ET
from pathlib import Path


class Collect(unittest.TextTestResult):
    def __init__(self, *a, **kw):
        super().__init__(*a, **kw)
        self.cases = []  # (id, seconds, problem or None)
        self._t = 0.0

    def startTest(self, test):
        self._t = time.monotonic()
        super().startTest(test)

    def _add(self, test, problem):
        self.cases.append((test.id(), time.monotonic() - self._t, problem))

    def addSuccess(self, test):
        super().addSuccess(test)
        self._add(test, None)

    def addFailure(self, test, err):
        super().addFailure(test, err)
        self._add(test, self.failures[-1][1])

    def addError(self, test, err):
        super().addError(test, err)
        self._add(test, self.errors[-1][1])

    def addSkip(self, test, reason):
        super().addSkip(test, reason)
        self._add(test, "skipped: " + reason)


def main(argv):
    if len(argv) != 3:
        print("usage: pytests.py DIR OUT.xml", file=sys.stderr)
        return 2
    sys.path.insert(0, argv[1])
    suite = unittest.defaultTestLoader.discover(argv[1], pattern="test_*.py")
    res = unittest.TextTestRunner(resultclass=Collect, verbosity=1).run(suite)
    root = ET.Element("testsuite", name=argv[1], tests=str(len(res.cases)),
                      failures=str(len(res.failures) + len(res.errors)), skipped=str(len(res.skipped)))
    for tid, secs, problem in res.cases:
        case = ET.SubElement(root, "testcase", name=tid, time=f"{secs:.3f}")
        if problem and problem.startswith("skipped: "):
            ET.SubElement(case, "skipped", message=problem)
        elif problem:
            ET.SubElement(case, "failure", message="failed").text = problem
    Path(argv[2]).parent.mkdir(parents=True, exist_ok=True)
    ET.ElementTree(root).write(argv[2], encoding="utf-8", xml_declaration=True)
    return 0 if res.wasSuccessful() else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv))
