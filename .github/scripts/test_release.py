import contextlib
from pathlib import Path
import tarfile
import tempfile
import unittest
from unittest.mock import patch
import zipfile

import release


class ReleaseTests(unittest.TestCase):
    def test_version(self):
        for value in ("0.1.0", "1.0.0-rc.1", "2.10.4-beta.3"):
            with patch.object(Path, "read_text", return_value=value + "\r\n"):
                self.assertEqual(release.read_version(), value)
        for value in ("", "v1.0.0", "1.0", "01.2.3", "1.2.3\nother=tag", "../2.0.0"):
            with patch.object(Path, "read_text", return_value=value), self.assertRaises(ValueError):
                release.read_version()

    def test_select_exact_notes_including_subsections(self):
        changelog = (
            "# History\n## [Unreleased]\nLater\n## [1.0.0-rc.1]\nPreview\n"
            "## [1.0.0] - 2026-12-01\n\n### Changes\n- 更新\n\n## [0.9.0]\nOlder\n"
        )
        self.assertEqual(release.release_notes("1.0.0", changelog), "### Changes\n- 更新\n")
        self.assertEqual(release.release_notes("1.0.0-rc.1", changelog), "Preview\n")
        for invalid in ("## [1.0.1]\nOther", "## [1.0.0]\n\n## [0.9.0]\nOld", changelog * 2):
            with self.assertRaises(ValueError):
                release.release_notes("1.0.0", invalid)

    def test_packages_contain_only_distribution_files(self):
        with tempfile.TemporaryDirectory() as tmp, contextlib.chdir(tmp):
            web = Path("frontend/dist")
            (web / "assets").mkdir(parents=True)
            Path("data").mkdir()
            for file in [*release.DOCS, "frpc-go", "frpc-go.exe", "data/db.sqlite",
                         "frontend/.env", web / "index.html"]:
                Path(file).write_bytes(b"fixture")
            with self.assertRaises(ValueError):
                release.package(Path("frpc-go"), "1.0.0", "linux-amd64")
            (web / "assets/index.js").write_bytes(b"console")
            for target in release.TARGETS:
                with self.subTest(target=target):
                    windows = target.startswith("windows-")
                    binary = "frpc-go.exe" if windows else "frpc-go"
                    output = release.package(Path(binary), "1.0.0", target)
                    prefix = f"frpc-go-v1.0.0-{target}/"
                    expected = {prefix + name for name in (
                        *release.DOCS, binary, "frontend/dist/index.html",
                        "frontend/dist/assets/index.js",
                    )}
                    if windows:
                        with zipfile.ZipFile(output) as archive:
                            self.assertIsNone(archive.testzip())
                            self.assertEqual(set(archive.namelist()), expected)
                    else:
                        with tarfile.open(output, "r:gz") as archive:
                            self.assertEqual(set(archive.getnames()), expected)
                            self.assertEqual(archive.getmember(prefix + binary).mode, 0o755)
