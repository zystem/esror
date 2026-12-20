"""Tests of tools/fuzz.py: the pure helpers, and a real run of `go test -fuzz` on a small module made here."""
import shutil
import subprocess
import sys
import tempfile
import unittest
import xml.etree.ElementTree as ET
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parents[1]))
import fuzz  # noqa: E402

FUZZ_PY = Path(fuzz.__file__)


class Helpers(unittest.TestCase):
    def test_divide(self):
        self.assertEqual(fuzz.divide(40, 8), [5] * 8)
        self.assertEqual(fuzz.divide(10, 3), [3, 3, 4])
        self.assertEqual(sum(fuzz.divide(1001, 7)), 1001)
        with self.assertRaises(ValueError):
            fuzz.divide(3, 8)  # a target must get a second
        with self.assertRaises(ValueError):
            fuzz.divide(10, 0)

    def test_progress_line(self):
        out = "fuzz: elapsed: 3s, execs: 1000 (300/sec), new interesting: 5 (total: 9)\n" \
              "fuzz: elapsed: 6s, execs: 2500 (500/sec), new interesting: 6 (total: 10)\nPASS\n"
        self.assertEqual(fuzz.last_execs(out), 2500)
        self.assertEqual(fuzz.last_elapsed(out, 99.0), 6.0)

    def test_elapsed_with_minutes_and_hours(self):
        # Go prints a duration: a run of 7m57s must not be read as 57 s (seen on Buildbot, 2026-12-20)
        for text, want in (("fuzz: elapsed: 7m57s, execs: 1 (1/sec)", 477.0),
                           ("fuzz: elapsed: 1h2m3s, execs: 1 (1/sec)", 3723.0),
                           ("fuzz: elapsed: 5m0s, execs: 1 (1/sec)", 300.0),
                           ("fuzz: elapsed: 0s, execs: 1 (1/sec)", 0.0)):
            self.assertEqual(fuzz.last_elapsed(text, 99.0), want, text)
        self.assertEqual(fuzz.last_execs("no progress"), 0)
        self.assertEqual(fuzz.last_elapsed("no progress", 7.5), 7.5)

    def test_seed_only_when_empty(self):
        with tempfile.TemporaryDirectory() as t:
            t = Path(t)
            (t / "seed").mkdir()
            (t / "seed" / "a").write_text("1")
            (t / "seed" / "b").write_text("2")
            self.assertEqual(fuzz.seed_if_empty(t / "corpus", t / "seed"), 2)
            (t / "corpus" / "c").write_text("3")
            (t / "corpus" / "a").unlink()
            self.assertEqual(fuzz.seed_if_empty(t / "corpus", t / "seed"), 0)  # not empty: left alone
            self.assertEqual(sorted(p.name for p in (t / "corpus").iterdir()), ["b", "c"])
            self.assertEqual(fuzz.seed_if_empty(t / "none", t / "no-seed-folder"), 0)

    def test_sync_does_not_overwrite(self):
        with tempfile.TemporaryDirectory() as t:
            t = Path(t)
            (t / "a").mkdir()
            (t / "a" / "x").write_text("new")
            (t / "b").mkdir()
            (t / "b" / "x").write_text("old")
            fuzz.sync(t / "a", t / "b")
            self.assertEqual((t / "b" / "x").read_text(), "old")


GO_MOD = "module example.com/m\n\ngo 1.20\n"
GO_FUZZ = '''package m

import "testing"

func FuzzBoom(f *testing.F) {
	f.Add([]byte("A"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 0 && b[0] == 'B' {
			panic("boom")
		}
	})
}

func FuzzFine(f *testing.F) {
	f.Add([]byte("A"))
	f.Fuzz(func(t *testing.T, b []byte) {
		n := 0
		for _, c := range b {
			if c > 'm' {
				n++
			}
			if c == 'x' && n > 2 {
				n += 5
			}
		}
		_ = n
	})
}
'''


class RealRun(unittest.TestCase):
    """A module of its own with tools/fuzz.py copied into it, so that the repository's tree is not touched."""

    def setUp(self):
        self.dir = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.dir, True)
        (self.dir / "tools").mkdir()
        shutil.copy(FUZZ_PY, self.dir / "tools" / "fuzz.py")
        (self.dir / "go.mod").write_text(GO_MOD)
        (self.dir / "m").mkdir()
        (self.dir / "m" / "m_test.go").write_text(GO_FUZZ)
        (self.dir / "m" / "m.go").write_text("package m\n")

    def run_fuzz(self, seconds):
        return subprocess.run([sys.executable, "-I", str(self.dir / "tools" / "fuzz.py"), "--seconds", str(seconds),
                               "--corpus", str(self.dir / "out" / "corpus"), "--crashes", str(self.dir / "out" / "crashes"),
                               "--junit", str(self.dir / "out" / "j.xml")], capture_output=True, text=True)

    def cases(self):
        suite = ET.parse(self.dir / "out" / "j.xml").getroot()
        out = {}
        for c in suite.iter("testcase"):
            props = {p.get("name"): p.get("value") for p in c.iter("property")}
            out[c.get("name")] = (props, c.find("failure") is not None)
        return suite, out

    def test_crash_is_moved_and_replayed(self):
        res = self.run_fuzz(20)
        self.assertEqual(res.returncode, 1, res.stdout + res.stderr)
        suite, cases = self.cases()
        self.assertEqual((suite.get("tests"), suite.get("failures")), ("2", "1"))
        self.assertTrue(cases["FuzzBoom"][1])
        self.assertFalse(cases["FuzzFine"][1])
        for props, _ in cases.values():  # every case has the four properties
            self.assertEqual(sorted(props), ["corpus_files", "execs", "seconds_measured", "seconds_requested"])
        crashes = list((self.dir / "out" / "crashes" / "FuzzBoom").iterdir())
        self.assertEqual(len(crashes), 1)
        self.assertFalse((self.dir / "m" / "testdata").exists(), "the crash must not stay in the tree")
        self.assertGreater(len(list((self.dir / "out" / "corpus" / "FuzzFine").iterdir())), 0)
        # the corpus folder holds the corpus of the targets only, never a build cache
        self.assertEqual(sorted(p.name for p in (self.dir / "out" / "corpus").iterdir()), ["FuzzBoom", "FuzzFine"])
        # the second run replays the saved crash first and fails on it at once, without fuzzing
        res = self.run_fuzz(20)
        self.assertEqual(res.returncode, 1)
        _, cases = self.cases()
        self.assertTrue(cases["FuzzBoom"][1])
        self.assertIn("saved input fails", res.stderr)
        self.assertFalse((self.dir / "m" / "testdata").exists(), "the replayed crash was removed again")


    def test_cache_flag(self):
        """With --cache the Go caches live there, and the corpus folder holds the corpus only."""
        out = self.dir / "out"
        res = subprocess.run([sys.executable, "-I", str(self.dir / "tools" / "fuzz.py"), "--seconds", "10",
                              "--corpus", str(out / "corpus"), "--crashes", str(out / "crashes"),
                              "--cache", str(out / "cache"), "--junit", str(out / "j.xml")],
                             capture_output=True, text=True)
        self.assertEqual(res.returncode, 1, res.stdout + res.stderr)  # FuzzBoom still fails
        self.assertEqual(sorted(p.name for p in (out / "cache").iterdir()), ["gocache", "gomod"])
        self.assertGreater(len(list((out / "cache" / "gocache").iterdir())), 0)
        self.assertEqual(sorted(p.name for p in (out / "corpus").iterdir()), ["FuzzBoom", "FuzzFine"])
        self.assertTrue(any((out / "cache" / "gocache" / "fuzz").rglob("FuzzFine")), "the fuzz corpus is in GOCACHE")


if __name__ == "__main__":
    unittest.main()
