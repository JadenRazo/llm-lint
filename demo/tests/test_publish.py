"""publish.py: what may be published, and that publishing is one plain commit.

The remote is a local bare repository. No test pushes anywhere else.
"""

from __future__ import annotations

import contextlib
import hashlib
import io
import json
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import support  # noqa: F401
import publish
import release
from versions import FIXTURE_VERSION, RENDERER_VERSION

BRANCH = "demo-media"


def git(*args: str, cwd: Path) -> str:
    return subprocess.run(["git", *args], cwd=cwd, env=publish.git_env(None), capture_output=True,
                          text=True, check=True).stdout


class PublishCase(unittest.TestCase):
    def setUp(self) -> None:
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        self.remote = self.tmp / "remote.git"
        git("init", "--quiet", "--bare", str(self.remote), cwd=self.tmp)

    def media(self, tag: str = "v0.5.0", name: str | None = None) -> Path:
        """Simulated media: the right leading bytes and a manifest that matches."""
        folder = self.tmp / (name or f"incoming-{tag}")
        folder.mkdir()
        (folder / "demo.gif").write_bytes(b"GIF89a" + tag.encode() * 50)
        (folder / "demo.mp4").write_bytes(b"\x00\x00\x00\x20ftypisom" + tag.encode() * 50)
        self.write_manifest(folder, tag)
        return folder

    def write_manifest(self, folder: Path, tag: str, **source: str) -> None:
        manifest = {
            "schema": 1, "variant": "release",
            "source": {"tag": tag, "version": tag[1:], "commit": "1" * 40, "archive": support.ARCHIVE,
                       "archive_sha256": "2" * 64, "binary_sha256": "3" * 64, "signature": "verified", **source},
            "fixture_version": FIXTURE_VERSION, "renderer_version": RENDERER_VERSION,
            "media": {n: {"sha256": hashlib.sha256((folder / n).read_bytes()).hexdigest(),
                          "bytes": (folder / n).stat().st_size} for n in publish.MEDIA},
        }
        (folder / "manifest.json").write_text(json.dumps(manifest), encoding="utf-8")

    def log(self) -> list[str]:
        return git("log", "--format=%H", BRANCH, cwd=self.remote).split()

    def push(self, folder: Path, tag: str) -> str:
        return publish.publish(folder, publish.validate(folder, tag), str(self.remote), BRANCH)


class Validate(PublishCase):
    def test_valid_media(self) -> None:
        self.assertEqual(publish.validate(self.media(), "v0.5.0")["source"]["tag"], "v0.5.0")

    def test_rejections(self) -> None:
        def extra(f): (f / "run.sh").write_text("#!/bin/sh\n")
        def missing(f): (f / "demo.mp4").unlink()
        def symlink(f): (f / "demo.gif").unlink(); (f / "demo.gif").symlink_to("/etc/hostname")
        def not_a_gif(f): (f / "demo.gif").write_bytes(b"#!/bin/sh\necho hi\n"); self.write_manifest(f, "v0.5.0")
        def oversize(f): (f / "demo.gif").write_bytes(b"GIF89a" + b"0" * 1_000_001); self.write_manifest(f, "v0.5.0")
        def tampered(f): (f / "demo.gif").write_bytes(b"GIF89a tampered after the manifest was written")
        def unsigned(f): self.write_manifest(f, "v0.5.0", signature="not verified")
        def other_renderer(f):
            m = json.loads((f / "manifest.json").read_text()); m["renderer_version"] = "0"
            (f / "manifest.json").write_text(json.dumps(m))
        def evergreen(f):
            m = json.loads((f / "manifest.json").read_text()); m["variant"] = "evergreen"
            (f / "manifest.json").write_text(json.dumps(m))
        def not_json(f): (f / "manifest.json").write_text("{ not json")
        def odd_archive(f): self.write_manifest(f, "v0.5.0", archive="x.tar.gz\n::error::owned")
        cases = {
            extra: "expected exactly", missing: "expected exactly", symlink: "not a regular file",
            not_a_gif: "does not look like", oversize: "the limit is", tampered: "demo.gif sha256",
            unsigned: "signature", other_renderer: "renderer version", evergreen: "variant",
            not_json: "not a valid demo manifest", odd_archive: "archive name",
        }
        for number, (damage, message) in enumerate(cases.items()):
            with self.subTest(damage.__name__):
                folder = self.media(name=f"case-{number}")
                damage(folder)
                with self.assertRaisesRegex(publish.PublishError, message):
                    publish.validate(folder, "v0.5.0")

    def test_media_for_another_release_is_rejected(self) -> None:
        with self.assertRaisesRegex(publish.PublishError, "tag"):
            publish.validate(self.media("v0.4.2"), "v0.5.0")
        with self.assertRaisesRegex(publish.PublishError, "tag"):
            publish.validate(self.media("v0.6.0-rc.1"), "v0.6.0-rc.1")


class Publish(PublishCase):
    def test_first_identical_and_newer_runs(self) -> None:
        first = self.media("v0.5.0")
        self.assertEqual(self.push(first, "v0.5.0"), "created")
        self.assertEqual(len(self.log()), 1)
        self.assertEqual(sorted(git("ls-tree", "-r", "--name-only", BRANCH, cwd=self.remote).split()),
                         ["README.md", "demo/demo.gif", "demo/demo.mp4", "demo/manifest.json"])

        # A second identical run makes no commit.
        self.assertEqual(self.push(first, "v0.5.0"), "unchanged")
        self.assertEqual(len(self.log()), 1)

        # A newer simulated release adds exactly one commit that changes the three files together.
        self.assertEqual(self.push(self.media("v0.6.0"), "v0.6.0"), "updated")
        newest, oldest = self.log()
        self.assertEqual(git("rev-parse", f"{newest}^", cwd=self.remote).strip(), oldest, "history is kept")
        self.assertEqual(sorted(git("diff", "--name-only", oldest, newest, cwd=self.remote).split()),
                         ["demo/demo.gif", "demo/demo.mp4", "demo/manifest.json"])
        shown = json.loads(git("show", f"{BRANCH}:demo/manifest.json", cwd=self.remote))
        self.assertEqual(shown["source"]["tag"], "v0.6.0")
        self.assertIn("v0.6.0", git("log", "-1", "--format=%s", BRANCH, cwd=self.remote))

    def test_a_branch_that_moved_is_never_overwritten(self) -> None:
        self.push(self.media("v0.5.0"), "v0.5.0")
        real_git = publish.git

        def racing_git(args, cwd, env, stdin=None):
            if args[0] == "push":  # someone else publishes between our fetch and our push
                other = self.tmp / "other"
                git("clone", "--quiet", "--branch", BRANCH, str(self.remote), str(other), cwd=self.tmp)
                (other / "note.txt").write_text("concurrent change\n")
                git("add", "note.txt", cwd=other)
                git("commit", "--quiet", "-m", "concurrent", cwd=other)
                git("push", "--quiet", "origin", BRANCH, cwd=other)
            return real_git(args, cwd, env, stdin)

        with mock.patch.object(publish, "git", side_effect=racing_git):
            with self.assertRaisesRegex(publish.PublishError, "git push failed"):
                self.push(self.media("v0.6.0"), "v0.6.0")
        self.assertEqual(git("log", "-1", "--format=%s", BRANCH, cwd=self.remote).strip(), "concurrent")
        shown = json.loads(git("show", f"{BRANCH}:demo/manifest.json", cwd=self.remote))
        self.assertEqual(shown["source"]["tag"], "v0.5.0", "the last good demo is retained")

    def test_recheck_before_writing(self) -> None:
        folder = self.media("v0.5.0")
        argv = ["publish", str(folder), "--tag", "v0.5.0", "--remote", str(self.remote)]
        output = self.tmp / "github-output"
        argv += ["--github-output", str(output)]
        with mock.patch.object(release, "resolve", return_value={"tag": "v0.6.0"}):
            self.assertEqual(publish.main(argv), 0)
        self.assertEqual(git("branch", "--list", BRANCH, cwd=self.remote).strip(), "", "superseded: nothing pushed")
        self.assertEqual(output.read_text(), "outcome=superseded\n")

        same = {"tag": "v0.5.0", "commit": "1" * 40, "digests": {support.ARCHIVE: "2" * 64}}
        moved = {**same, "commit": "9" * 40}
        replaced = {**same, "digests": {support.ARCHIVE: "9" * 64}}
        for candidate, message in ((moved, "different commit"), (replaced, "archive changed")):
            printed = io.StringIO()
            with mock.patch.object(release, "resolve", return_value=candidate), contextlib.redirect_stderr(printed):
                self.assertEqual(publish.main(argv), 1)
            self.assertIn(message, printed.getvalue())
            self.assertEqual(git("branch", "--list", BRANCH, cwd=self.remote).strip(), "")

        with mock.patch.object(release, "resolve", return_value=same):
            self.assertEqual(publish.main(argv), 0)
        self.assertEqual(len(self.log()), 1)
        self.assertEqual(output.read_text(), "outcome=superseded\noutcome=created\n")

    def publish_as_newer_tooling(self, tag: str) -> None:
        folder = self.media(tag, name="newer-tooling")
        manifest = json.loads((folder / "manifest.json").read_text())
        manifest["renderer_version"] = str(int(manifest["renderer_version"]) + 1)
        (folder / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
        # Not validated on purpose: this stands in for a publish by later code.
        publish.publish(folder, manifest, str(self.remote), BRANCH)

    def test_rerunning_only_the_publish_job_cannot_undo_newer_tooling(self) -> None:
        # "Re-run failed jobs" on an old run skips resolve and its decision, so
        # the publisher has to notice by itself what the branch already holds.
        self.publish_as_newer_tooling("v0.5.0")
        tip = git("rev-parse", BRANCH, cwd=self.remote)
        old = self.media("v0.5.0")
        with self.assertRaisesRegex(publish.Superseded, "newer demo tooling"):
            self.push(old, "v0.5.0")
        with self.assertRaisesRegex(publish.Superseded, "newer demo tooling"):
            publish.publish(old, publish.validate(old, "v0.5.0"), str(self.remote), BRANCH, allow_downgrade=True)
        output = self.tmp / "github-output"
        printed = io.StringIO()
        with contextlib.redirect_stdout(printed):
            code = publish.main(["publish", str(old), "--tag", "v0.5.0", "--remote", str(self.remote),
                                 "--no-recheck", "--github-output", str(output)])
        self.assertEqual((code, output.read_text()), (0, "outcome=superseded\n"))
        self.assertIn("was not published", printed.getvalue())
        self.assertEqual(git("rev-parse", BRANCH, cwd=self.remote), tip, "the branch did not move")

    def test_rerunning_only_the_publish_job_cannot_downgrade_the_release(self) -> None:
        self.assertEqual(self.push(self.media("v0.6.0"), "v0.6.0"), "created")
        old = self.media("v0.5.0")
        with self.assertRaisesRegex(publish.Superseded, "shows v0.6.0, newer than v0.5.0"):
            self.push(old, "v0.5.0")
        self.assertEqual(len(self.log()), 1)
        self.assertEqual(publish.publish(old, publish.validate(old, "v0.5.0"), str(self.remote), BRANCH,
                                         allow_downgrade=True), "updated")

    def test_an_incomplete_newer_release_supersedes_instead_of_failing(self) -> None:
        folder = self.media("v0.5.0")
        output = self.tmp / "github-output"
        argv = ["publish", str(folder), "--tag", "v0.5.0", "--remote", str(self.remote),
                "--github-output", str(output)]
        newer = release.ReleaseError("not ready: v0.6.0 does not have checksums.txt yet")
        newer.tag = "v0.6.0"
        with mock.patch.object(release, "resolve", side_effect=newer):
            self.assertEqual(publish.main(argv), 0)
        self.assertEqual(output.read_text(), "outcome=superseded\n")
        same = release.ReleaseError("not ready: v0.5.0 does not have checksums.txt yet")
        same.tag = "v0.5.0"
        for failure in (same, release.ReleaseError("GitHub API unreachable")):
            with mock.patch.object(release, "resolve", side_effect=failure), \
                    contextlib.redirect_stderr(io.StringIO()):
                self.assertEqual(publish.main(argv), 1)
        self.assertEqual(git("branch", "--list", BRANCH, cwd=self.remote).strip(), "")

    def test_a_failed_push_does_not_claim_nothing_was_pushed(self) -> None:
        folder = self.media("v0.5.0")
        printed = io.StringIO()
        with contextlib.redirect_stderr(printed):
            code = publish.main(["publish", str(folder), "--tag", "v0.5.0", "--no-recheck",
                                 "--remote", str(self.tmp / "no-such-remote.git")])
        self.assertEqual(code, 1)
        real_git = publish.git

        def dropped(args, cwd, env, stdin=None):
            if args[0] == "push":
                raise publish.PublishError("git push timed out")
            return real_git(args, cwd, env, stdin)

        printed = io.StringIO()
        with mock.patch.object(publish, "git", side_effect=dropped), contextlib.redirect_stderr(printed):
            code = publish.main(["publish", str(folder), "--tag", "v0.5.0", "--no-recheck",
                                 "--remote", str(self.remote)])
        self.assertEqual(code, 1)
        self.assertIn("check the branch before retrying", printed.getvalue())
        self.assertNotIn("nothing was pushed", printed.getvalue())

    def test_nothing_already_on_the_branch_can_steer_the_publisher(self) -> None:
        # Someone with write access prepares the branch: demo is a link that
        # points outside, attributes rewrite file contents, and a stray file.
        outside = self.tmp / "outside"
        outside.mkdir()
        seed = self.tmp / "seed"
        git("init", "--quiet", f"--initial-branch={BRANCH}", str(seed), cwd=self.tmp)
        (seed / "demo").symlink_to(outside)
        (seed / ".gitattributes").write_text("* text eol=crlf ident\n*.gif working-tree-encoding=UTF-16\n")
        (seed / "run-me.sh").write_text("#!/bin/sh\n")
        git("add", "-A", cwd=seed)
        git("commit", "--quiet", "-m", "hostile", cwd=seed)
        git("push", "--quiet", str(self.remote), BRANCH, cwd=seed)

        folder = self.media("v0.5.0")
        self.assertEqual(self.push(folder, "v0.5.0"), "updated")
        self.assertEqual(list(outside.iterdir()), [], "nothing was written through the link")
        entries = git("ls-tree", "-r", BRANCH, cwd=self.remote).splitlines()
        self.assertEqual(sorted(line.split("\t")[1] for line in entries),
                         ["README.md", "demo/demo.gif", "demo/demo.mp4", "demo/manifest.json"])
        self.assertTrue(all(line.startswith("100644 blob ") for line in entries), entries)
        for name in publish.ALLOWED:
            stored = subprocess.run(["git", "cat-file", "blob", f"{BRANCH}:demo/{name}"], cwd=self.remote,
                                    env=publish.git_env(None), capture_output=True, check=True).stdout
            self.assertEqual(stored, (folder / name).read_bytes(), f"{name} is stored byte for byte")
        self.assertEqual(self.push(folder, "v0.5.0"), "unchanged")

    def test_invalid_media_is_not_published(self) -> None:
        folder = self.media("v0.5.0")
        (folder / "demo.gif").write_bytes(b"GIF89a changed")
        self.assertEqual(publish.main(["publish", str(folder), "--tag", "v0.5.0", "--remote", str(self.remote),
                                       "--no-recheck"]), 1)
        self.assertEqual(git("branch", "--list", BRANCH, cwd=self.remote).strip(), "")

    def test_the_token_travels_only_in_the_environment(self) -> None:
        env = publish.git_env("s3cret")
        self.assertEqual(env["GIT_CONFIG_KEY_0"], "http.https://github.com/.extraheader")
        self.assertNotIn("s3cret", " ".join(env.values()))  # stored base64-encoded, never as a URL
        self.assertNotIn("GIT_CONFIG_COUNT", publish.git_env(None))


class VerifyLive(PublishCase):
    def serve(self, folder: Path, stale_reads: int = 0):
        gif_reads = {"n": 0}

        def fetch(url: str) -> bytes:
            name = url.rsplit("/", 1)[1]
            if name == "demo.gif":
                gif_reads["n"] += 1
                if gif_reads["n"] <= stale_reads:
                    return b"GIF89a an older cached copy"
            return (folder / name).read_bytes()
        return fetch

    def test_live_files_match(self) -> None:
        folder = self.media()
        manifest = publish.verify_live(support.REPO, BRANCH, 3, 0, fetch=self.serve(folder), sleep=lambda _: None)
        self.assertEqual(manifest["source"]["tag"], "v0.5.0")

    def test_an_older_cached_set_does_not_pass_as_the_new_one(self) -> None:
        old, new = self.media("v0.5.0"), self.media("v0.6.0")
        expected = json.loads((new / "manifest.json").read_text())
        reads = {"manifest": 0}

        def cdn(url: str) -> bytes:  # serves the complete old set twice, then the new one
            name = url.rsplit("/", 1)[1]
            if name == "manifest.json":
                reads["manifest"] += 1
            return ((old if reads["manifest"] <= 2 else new) / name).read_bytes()

        waits = []
        live = publish.verify_live(support.REPO, BRANCH, 5, 9, expected=expected, fetch=cdn, sleep=waits.append)
        self.assertEqual((live["source"]["tag"], waits), ("v0.6.0", [9, 9]))
        with self.assertRaisesRegex(publish.PublishError, "not the manifest that was just published"):
            publish.verify_live(support.REPO, BRANCH, 2, 0, expected=expected,
                                fetch=lambda url: (old / url.rsplit("/", 1)[1]).read_bytes(), sleep=lambda _: None)
        with self.assertRaisesRegex(publish.PublishError, "does not show v0.6.0 yet"):
            publish.verify_live(support.REPO, BRANCH, 2, 0, tag="v0.6.0",
                                fetch=lambda url: (old / url.rsplit("/", 1)[1]).read_bytes(), sleep=lambda _: None)

    def test_a_dropped_connection_during_the_live_check_is_retried(self) -> None:
        import http.client
        folder = self.media("v0.5.0")
        calls = {"n": 0}

        def flaky(url: str) -> bytes:
            calls["n"] += 1
            if calls["n"] == 1:
                raise http.client.IncompleteRead(b"")
            if calls["n"] == 2:
                raise ConnectionResetError("reset")
            return (folder / url.rsplit("/", 1)[1]).read_bytes()

        live = publish.verify_live(support.REPO, BRANCH, 5, 0, fetch=flaky, sleep=lambda _: None)
        self.assertEqual(live["source"]["tag"], "v0.5.0")

    def test_a_failed_live_check_does_not_claim_nothing_was_published(self) -> None:
        printed = io.StringIO()
        with mock.patch.object(publish, "verify_live", side_effect=publish.PublishError("still cached")), \
                contextlib.redirect_stderr(printed):
            self.assertEqual(publish.main(["verify-live", "--attempts", "1"]), 1)
        self.assertIn("may already hold new media", printed.getvalue())
        self.assertNotIn("unchanged", printed.getvalue())

    def test_cdn_lag_is_retried_then_reported(self) -> None:
        folder = self.media()
        waits = []
        publish.verify_live(support.REPO, BRANCH, 5, 7, fetch=self.serve(folder, stale_reads=2), sleep=waits.append)
        self.assertEqual(waits, [7, 7])
        with self.assertRaisesRegex(publish.PublishError, "do not match the published manifest yet"):
            publish.verify_live(support.REPO, BRANCH, 2, 0, fetch=self.serve(folder, stale_reads=99),
                                sleep=lambda _: None)


if __name__ == "__main__":
    unittest.main()
