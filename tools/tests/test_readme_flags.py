"""The README lists every flag of esror, and only the flags it has."""
import re
import subprocess
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


class ReadmeFlags(unittest.TestCase):
    def test_every_flag_has_its_line(self):
        res = subprocess.run(["go", "run", "./cmd/esror", "-h"], cwd=ROOT, capture_output=True, text=True, check=False)
        flags = set(re.findall(r"^  -([a-z-]+)", res.stderr + res.stdout, re.M))
        self.assertGreaterEqual(len(flags), 8, res.stderr)
        text = (ROOT / "README.md").read_text(encoding="utf-8")
        rows = set(re.findall(r"^\| `-([a-z-]+)", text, re.M))
        self.assertEqual(flags, rows, "README flag table and `esror -h` differ")


if __name__ == "__main__":
    unittest.main()
