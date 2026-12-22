import hashlib
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))
import release  # noqa: E402


class ChangelogTests(unittest.TestCase):
    TEXT = "# Changelog\n\n## Unreleased\n\n## 0.2.0 - 2026-12-19\n\n## 0.10.0 - 2026-12-20\n"

    def test_found(self):
        self.assertTrue(release.has_changelog_section(self.TEXT, "0.2.0"))
        self.assertTrue(release.has_changelog_section(self.TEXT, "0.10.0"))

    def test_missing(self):
        self.assertFalse(release.has_changelog_section(self.TEXT, "0.3.0"))
        self.assertFalse(release.has_changelog_section(self.TEXT, "0.1.0"))  # not a prefix match of 0.10.0
        self.assertFalse(release.has_changelog_section(self.TEXT, "0.2"))


class VersionTests(unittest.TestCase):
    def test_tag(self):
        self.assertEqual(release.version_of("v1.2.3"), "1.2.3")
        self.assertEqual(release.version_of("v1.2.3-rc.1"), "1.2.3-rc.1")
        for bad in ("1.2.3", "v1.2", "v1.2.3.4", "vx", "", "v1.2.3 "):
            with self.assertRaises(release.Fail, msg=bad):
                release.version_of(bad)

    def test_chart_versions(self):
        text = 'apiVersion: v2\nname: esror\nversion: 0.1.0\nappVersion: "0.1.0"\n'
        self.assertEqual(release.chart_versions(text), ("0.1.0", "0.1.0"))
        with self.assertRaises(release.Fail):
            release.chart_versions("version: 0.1.0\n")

    def test_repo_chart_matches_itself(self):
        text = (Path(__file__).parents[2] / "charts/esror/Chart.yaml").read_text()
        v, a = release.chart_versions(text)
        self.assertEqual(v, a, "Chart.yaml version and appVersion must agree: the tag sets both")


class ArchiveTests(unittest.TestCase):
    FILES = {"esror": (b"binary", 0o755), "LICENSE": (b"mit", 0o644)}

    def test_same_input_same_bytes(self):
        a = release.tar_gz(self.FILES, 1_700_000_000)
        b = release.tar_gz(dict(reversed(list(self.FILES.items()))), 1_700_000_000)
        self.assertEqual(hashlib.sha256(a).hexdigest(), hashlib.sha256(b).hexdigest())

    def test_other_time_other_bytes(self):
        self.assertNotEqual(release.tar_gz(self.FILES, 1), release.tar_gz(self.FILES, 2))

    def test_content(self):
        import io
        import tarfile
        with tarfile.open(fileobj=io.BytesIO(release.tar_gz(self.FILES, 5)), mode="r:gz") as tf:
            names = [m.name for m in tf.getmembers()]
            self.assertEqual(names, ["LICENSE", "esror"])
            m = tf.getmember("esror")
            self.assertEqual((m.uid, m.gid, m.mode, m.mtime), (0, 0, 0o755, 5))


class PushDigestTests(unittest.TestCase):
    def test_found_in_the_output(self):
        d = "sha256:" + "ab" * 32
        self.assertEqual(release.push_digest(f"Pushed: ghcr.io/x/charts/esror:0.1.0\nDigest: {d}\n"), d)

    def test_missing(self):
        for text in ("", "Pushed: ghcr.io/x:0.1.0\n", "Digest: sha256:short\n"):
            with self.assertRaises(release.Fail, msg=text):
                release.push_digest(text)


class DigestTests(unittest.TestCase):
    def test_digest_pattern(self):
        self.assertTrue(release.DIGEST.match("sha256:" + "a" * 64))
        for bad in ("sha256:abc", "md5:" + "a" * 64, "sha256:" + "A" * 64, ""):
            self.assertIsNone(release.DIGEST.match(bad))


if __name__ == "__main__":
    unittest.main()
