"""release.py: which release to show, and whether its download can be trusted.

Release metadata is recorded from the real v0.5.0 release; every other version
here is that record relabelled and is simulated.
"""

from __future__ import annotations

import copy
import hashlib
import io
import json
import os
import shutil
import stat
import sys
import tarfile
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import support
import release
from versions import FIXTURE_VERSION, RENDERER_VERSION

ARCHIVE = support.ARCHIVE
REPO = support.REPO


def manifest_for(rel: dict, **changes: str) -> dict:
    """The manifest a successful publish of this release would have written."""
    digest = next(a["digest"] for a in rel["assets"] if a["name"] == ARCHIVE)[len("sha256:"):]
    manifest = {
        "source": {"tag": rel["tag_name"], "archive": ARCHIVE, "archive_sha256": digest},
        "fixture_version": FIXTURE_VERSION,
        "renderer_version": RENDERER_VERSION,
    }
    manifest.update(changes)
    return manifest


def decide(rel, manifest, npm_sync="in-sync", **options) -> dict:
    return release.decide(rel, manifest, repo=REPO, archive=ARCHIVE, npm_sync=npm_sync, **options)


class Decide(unittest.TestCase):
    def setUp(self) -> None:
        self.v050 = support.recorded_release()
        self.v060 = support.simulated_release("v0.6.0")

    def test_real_stable_release_first_run(self) -> None:
        self.assertEqual(decide(self.v050, None)["action"], "publish")
        self.assertEqual(decide(self.v050, None)["tag"], "v0.5.0")

    def test_second_identical_run_changes_nothing(self) -> None:
        self.assertEqual(decide(self.v050, manifest_for(self.v050))["action"], "none")

    def test_newer_release_replaces_the_demo(self) -> None:
        decision = decide(self.v060, manifest_for(self.v050))
        self.assertEqual((decision["action"], decision["tag"]), ("publish", "v0.6.0"))

    def test_older_rerun_is_ignored(self) -> None:
        # A re-run of an old release workflow still resolves the latest stable
        # release, which is already shown.
        self.assertEqual(decide(self.v060, manifest_for(self.v060))["action"], "none")
        # And if "latest" itself is older than what is shown, the demo stays.
        decision = decide(self.v050, manifest_for(self.v060))
        self.assertEqual(decision["action"], "skip")
        self.assertIn("shows v0.6.0, newer than v0.5.0", decision["reason"])
        self.assertEqual(decide(self.v050, manifest_for(self.v060), allow_downgrade=True)["action"], "publish")

    def test_versions_compare_numerically(self) -> None:
        v0100 = support.simulated_release("v0.10.0")
        self.assertEqual(decide(v0100, manifest_for(support.simulated_release("v0.9.0")))["action"], "publish")

    def test_prereleases_drafts_and_incomplete_releases_are_skipped(self) -> None:
        cases = {}
        cases["prerelease flag"] = {**copy.deepcopy(self.v060), "prerelease": True}
        cases["prerelease tag"] = support.simulated_release("v0.6.0-rc.1")
        cases["draft"] = {**copy.deepcopy(self.v060), "draft": True}
        cases["unpublished"] = {**copy.deepcopy(self.v060), "published_at": None}
        missing = copy.deepcopy(self.v060)
        missing["assets"] = [a for a in missing["assets"] if a["name"] != "checksums.txt.bundle"]
        cases["no signature yet"] = missing
        uploading = copy.deepcopy(self.v060)
        next(a for a in uploading["assets"] if a["name"] == ARCHIVE)["state"] = "new"
        cases["archive still uploading"] = uploading
        for name, rel in cases.items():
            with self.subTest(name):
                decision = decide(rel, manifest_for(self.v050))
                self.assertEqual(decision["action"], "skip", decision)
        self.assertEqual(decide(None, None)["action"], "skip")

    def test_a_release_npm_does_not_serve_yet_is_skipped(self) -> None:
        decision = decide(self.v060, manifest_for(self.v050), npm_sync="skew")
        self.assertEqual((decision["action"], decision["tag"]), ("skip", "v0.6.0"))

    def test_changed_inputs_republish_the_same_release(self) -> None:
        self.assertEqual(decide(self.v050, manifest_for(self.v050, renderer_version="0"))["action"], "publish")
        self.assertEqual(decide(self.v050, manifest_for(self.v050, fixture_version="0"))["action"], "publish")
        replaced = manifest_for(self.v050)
        replaced["source"]["archive_sha256"] = "0" * 64
        self.assertEqual(decide(self.v050, replaced)["action"], "publish")
        self.assertEqual(decide(self.v050, {})["action"], "publish")

    def test_rerun_of_an_old_run_cannot_undo_newer_tooling(self) -> None:
        # A re-run executes the code of its original commit. If the published
        # media was drawn by a later renderer or fixture, leave it alone.
        for field in ("renderer_version", "fixture_version"):
            newer = manifest_for(self.v050, **{field: str(int(RENDERER_VERSION) + 1)})
            with self.subTest(field):
                self.assertEqual(decide(self.v050, newer)["action"], "skip")
                self.assertEqual(decide(self.v060, newer)["action"], "skip")
                self.assertEqual(decide(self.v060, newer, allow_downgrade=True)["action"], "skip")

    def test_a_hostile_published_manifest_cannot_steer_the_workflow(self) -> None:
        hostile = manifest_for(self.v050)
        hostile["source"]["archive"] = "x.tar.gz\naction=publish\ntag=v9.9.9\n::error::owned"
        decision = decide(self.v050, hostile)
        self.assertEqual((decision["action"], decision["tag"]), ("publish", "v0.5.0"))
        self.assertNotIn("v9.9.9", json.dumps(decision))

        client = mock.Mock()
        client.latest_release.return_value = self.v050
        client.published_manifest.return_value = hostile
        with tempfile.TemporaryDirectory() as tmp, mock.patch.object(release, "GitHub", return_value=client), \
                mock.patch("sys.stdout", new_callable=io.StringIO) as printed:
            output = Path(tmp) / "github-output"
            code = release.main(["decide", "--npm-sync", "in-sync", "--archive", ARCHIVE,
                                 "--github-output", str(output)])
            self.assertEqual(code, 0)
            self.assertEqual(output.read_text(), "action=publish\ntag=v0.5.0\n")
        self.assertNotIn("v9.9.9", printed.getvalue())

    def test_malformed_published_manifests_do_not_crash_the_decision(self) -> None:
        huge = "v" + "9" * 5000 + ".0.0"
        cases = {
            "infinite version": manifest_for(self.v050, renderer_version=float("inf")),
            "numeric version": manifest_for(self.v050, renderer_version=7),
            "huge version": manifest_for(self.v050, fixture_version="9" * 5000),
            "huge tag": manifest_for(self.v050, source={"tag": huge}),
            "newline tag": manifest_for(self.v050, source={"tag": "v9.9.9\n"}),
            "source is a list": {"source": []},
            "manifest is empty": {},
        }
        for name, manifest in cases.items():
            with self.subTest(name):
                decision = decide(self.v050, manifest)
                self.assertEqual((decision["action"], decision["tag"]), ("publish", "v0.5.0"))
                self.assertIsNone(release.keep_published(manifest, "v0.5.0"))
        self.assertIsNone(release.keep_published(None, "v0.5.0"))
        self.assertIsNone(release.keep_published("text", "v0.5.0"))

    def test_latest_release_changing_during_the_npm_check_is_skipped(self) -> None:
        client = mock.Mock()
        client.latest_release.return_value = self.v060
        client.published_manifest.return_value = manifest_for(self.v050)
        for expect, action in (("v0.5.0", "skip"), ("v0.6.0", "publish"), (None, "publish")):
            argv = ["decide", "--npm-sync", "in-sync", "--archive", ARCHIVE] + (["--expect-tag", expect] if expect else [])
            with self.subTest(expect), mock.patch.object(release, "GitHub", return_value=client), \
                    mock.patch("sys.stdout", new_callable=io.StringIO) as printed:
                self.assertEqual(release.main(argv), 0)
                self.assertEqual(json.loads(printed.getvalue())["action"], action)

    def test_log_safe(self) -> None:
        text = "failed:\n::error::x\n   ::set-output name=a::b\n##[error]y\nplain :: text\nmid ##[warning]z\rcr ::error::w\r::error::v"
        safe = release.log_safe(text)
        self.assertNotIn("##[", safe)
        self.assertNotIn("\r", safe)
        self.assertEqual([line for line in safe.splitlines() if line.lstrip().startswith(("::", "##["))], [])
        self.assertIn("| ::error::x", safe)
        self.assertIn("plain :: text", safe)

    def test_assets_must_come_from_this_repository(self) -> None:
        foreign = copy.deepcopy(self.v050)
        asset = next(a for a in foreign["assets"] if a["name"] == ARCHIVE)
        asset["browser_download_url"] = asset["browser_download_url"].replace(REPO, "someone-else/llm-lint")
        with self.assertRaisesRegex(release.ReleaseError, "not served from"):
            decide(foreign, None)


class Fetch(unittest.TestCase):
    """Downloads are simulated from a local folder; cosign is a stand-in script."""

    def setUp(self) -> None:
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        self.served = self.tmp / "served"
        self.served.mkdir()
        self.binary = support.make_fake_cli(self.tmp / "payload").read_bytes()
        self.write_archive(self.binary)
        (self.served / "checksums.txt.bundle").write_text("{}", encoding="utf-8")
        self.candidate = {
            "tag": "v0.5.0", "version": "0.5.0",
            "urls": {name: f"simulated://{name}" for name in (*release.SIGNED, ARCHIVE)},
            "digests": {},
        }
        self.cosign_log = self.tmp / "cosign-args.txt"

    def write_archive(self, payload: bytes, member: tarfile.TarInfo | None = None) -> None:
        with tarfile.open(self.served / ARCHIVE, "w:gz") as tar:
            readme = tarfile.TarInfo("README.md")
            readme.size = 2
            tar.addfile(readme, io.BytesIO(b"hi"))
            if member is None:
                member = tarfile.TarInfo("llm-lint")
                member.size = len(payload)
                member.mode = 0o755
                tar.addfile(member, io.BytesIO(payload))
            else:
                tar.addfile(member)
        self.write_checksums()

    def write_checksums(self) -> None:
        digest = hashlib.sha256((self.served / ARCHIVE).read_bytes()).hexdigest()
        (self.served / "checksums.txt").write_text(f"{digest}  {ARCHIVE}\n", encoding="utf-8")

    def cosign(self, code: int = 0) -> str:
        path = self.tmp / f"cosign-{code}"
        path.write_text(
            f"#!{sys.executable}\nimport sys\n"
            f"open({str(self.cosign_log)!r}, 'w').write('\\n'.join(sys.argv[1:]))\n"
            f"sys.stderr.write('simulated signature mismatch' if {code} else '')\nsys.exit({code})\n",
            encoding="utf-8")
        path.chmod(path.stat().st_mode | stat.S_IXUSR)
        return str(path)

    def fetch(self, name: str = "dest", **options):
        def download(url: str, target: Path) -> None:
            shutil.copyfile(self.served / url.removeprefix("simulated://"), target)
        return release.fetch(self.candidate, REPO, self.tmp / name, archive=ARCHIVE, download=download, **options)

    def test_verified_download(self) -> None:
        result = self.fetch(cosign=self.cosign())
        self.assertEqual(result["signature"], "verified")
        self.assertEqual(Path(result["binary"]).read_bytes(), self.binary)
        self.assertTrue(os.access(result["binary"], os.X_OK))
        args = self.cosign_log.read_text().split("\n")
        self.assertEqual(args[0], "verify-blob")
        self.assertEqual(args[args.index("--certificate-identity") + 1],
                         f"https://github.com/{REPO}/.github/workflows/release.yml@refs/tags/v0.5.0")
        self.assertEqual(args[args.index("--certificate-oidc-issuer") + 1],
                         "https://token.actions.githubusercontent.com")

    def test_corrupt_download(self) -> None:
        data = bytearray((self.served / ARCHIVE).read_bytes())
        data[len(data) // 2] ^= 0xFF
        (self.served / ARCHIVE).write_bytes(bytes(data))
        with self.assertRaisesRegex(release.ReleaseError, "checksums.txt says"):
            self.fetch(cosign=self.cosign())

    def test_archive_missing_from_checksums(self) -> None:
        (self.served / "checksums.txt").write_text(f"{'0' * 64}  other.tar.gz\n", encoding="utf-8")
        with self.assertRaisesRegex(release.ReleaseError, "does not list"):
            self.fetch(cosign=self.cosign())

    def test_download_that_differs_from_the_published_digest(self) -> None:
        self.candidate["digests"][ARCHIVE] = "0" * 64
        with self.assertRaisesRegex(release.ReleaseError, "digest GitHub reports"):
            self.fetch(cosign=self.cosign())

    def test_signature_failure(self) -> None:
        with self.assertRaisesRegex(release.ReleaseError, "is not signed by"):
            self.fetch(cosign=self.cosign(1))
        self.assertFalse((self.tmp / "dest" / "bin").exists(), "nothing is unpacked before the signature passes")

    def test_cosign_is_required_unless_explicitly_skipped(self) -> None:
        with mock.patch.object(release.shutil, "which", return_value=None):
            with self.assertRaisesRegex(release.ReleaseError, "cosign is required"):
                self.fetch()
            self.assertEqual(self.fetch("skipped", skip_signature=True)["signature"], "not verified")

    def test_archive_without_a_plain_binary(self) -> None:
        link = tarfile.TarInfo("llm-lint")
        link.type = tarfile.SYMTYPE
        link.linkname = "/bin/sh"
        self.write_archive(b"", link)
        with self.assertRaisesRegex(release.ReleaseError, "exactly one llm-lint binary"):
            self.fetch(cosign=self.cosign())

    def test_unreadable_archive(self) -> None:
        (self.served / ARCHIVE).write_bytes(b"not a tarball")
        self.write_checksums()
        with self.assertRaisesRegex(release.ReleaseError, "not a readable release archive"):
            self.fetch(cosign=self.cosign())


class Verified(unittest.TestCase):
    def test_a_download_changed_between_steps_is_refused(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            binary = support.make_fake_cli(folder / "bin")
            source = {"tag": "v0.5.0", "version": "0.5.0", "commit": "1" * 40, "archive": ARCHIVE,
                      "archive_sha256": "2" * 64, "signature": "verified",
                      "binary_sha256": hashlib.sha256(binary.read_bytes()).hexdigest()}
            (folder / "source.json").write_text(json.dumps(source))
            self.assertEqual(release.load_verified(folder)["tag"], "v0.5.0")
            binary.write_bytes(binary.read_bytes() + b"# changed")
            with self.assertRaisesRegex(release.ReleaseError, "does not hold the binary"):
                release.load_verified(folder)
            (folder / "source.json").write_text("{}")
            with self.assertRaisesRegex(release.ReleaseError, "not a verified release download"):
                release.load_verified(folder)


class Resolve(unittest.TestCase):
    def test_resolve_uses_the_tag_commit_and_refuses_unready_releases(self) -> None:
        client = mock.Mock()
        client.latest_release.return_value = support.recorded_release()
        client.tag_commit.return_value = "205297d55a4bea38a841994a30a9f8edd2ceb2fd"
        candidate = release.resolve(client, REPO, ARCHIVE)
        self.assertEqual((candidate["tag"], candidate["commit"][:7]), ("v0.5.0", "205297d"))
        client.tag_commit.assert_called_once_with("v0.5.0")
        client.release.return_value = {**support.simulated_release("v0.6.0"), "draft": True}
        with self.assertRaisesRegex(release.ReleaseError, "not ready"):
            release.resolve(client, REPO, ARCHIVE, "v0.6.0")
        client.release.return_value = None
        with self.assertRaisesRegex(release.ReleaseError, "no published release"):
            release.resolve(client, REPO, ARCHIVE, "v9.9.9")


if __name__ == "__main__":
    unittest.main()
