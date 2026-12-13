"""capture.py against a simulated CLI, plus one opt-in run of a real binary."""

from __future__ import annotations

import contextlib
import io
import os
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import support  # noqa: F401  (puts demo/ on sys.path)
import build
import capture


def workflow_commands(text: str) -> list[str]:
    """Lines a GitHub runner would act on: it ignores leading spaces."""
    return [line for line in text.splitlines() if line.lstrip().startswith(("::", "##["))]


class SimulatedCapture(unittest.TestCase):
    def setUp(self) -> None:
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)

    def run_mode(self, mode: str = "ok", version: str = "0.5.0", expect: str | None = "0.5.0") -> dict:
        return capture.capture(support.make_fake_cli(self.tmp / mode, version, mode), expect)

    def test_expected_behaviour_is_captured(self) -> None:
        data = self.run_mode()
        self.assertEqual([s["id"] for s in data["scenes"]],
                         ["scan", "ci-failing", "fix-preview", "fix", "ci-fixed"])
        self.assertEqual([s["exit_code"] for s in data["scenes"]], [1, 1, 1, 0, 0])
        self.assertEqual([s["surface"] for s in data["scenes"]], ["terminal", "ci", "terminal", "terminal", "ci"])
        self.assertEqual(data["scenes"][1]["command"], data["scenes"][4]["command"])
        self.assertEqual(data["scenes"][1]["display"],
                         {"level": "error", "file": "CLAUDE.md", "title": "LLM001: CLAUDE.md committed"})
        self.assertEqual(data["scenes"][2]["display"]["summary"], "would fix: … 1 index entries untracked")
        self.assertEqual(data["scenes"][4]["display"]["result"], "No findings.")
        self.assertNotEqual(data["example"]["scanned_commit"], data["example"]["fixed_commit"])

    def test_spacing_changes_alone_do_not_invalidate_the_demo(self) -> None:
        data = self.run_mode("respaced")
        self.assertEqual(data["scenes"][0]["display"]["finding"],
                         ["✗  LLM001 error CLAUDE.md committed", "  └── CLAUDE.md"])

    def test_a_newer_simulated_version_is_reported_as_itself(self) -> None:
        data = self.run_mode(version="0.6.0", expect="0.6.0")
        self.assertEqual(data["tool"]["version"], "0.6.0")
        self.assertTrue(data["tool"]["stable"])

    def test_development_builds_are_not_stable(self) -> None:
        self.assertFalse(self.run_mode(version="0.5.1-next", expect=None)["tool"]["stable"])

    def test_version_mismatch_stops_the_capture(self) -> None:
        with self.assertRaisesRegex(capture.CaptureError, "reports version '0.6.0', expected '0.5.0'"):
            self.run_mode(version="0.6.0", expect="0.5.0")

    def test_unexpected_behaviour_stops_the_capture(self) -> None:
        cases = {
            "version-drift": "reports name versions",
            "extra-finding": "expected exactly one LLM001",
            "no-annotation": "expected one error annotation",
            "chatty": "unexpected output from the GitHub reporter",
            "config-error": "internal or configuration error",
            "stale-baseline": "stale baseline",
            "preview-mutates": "preview changed files, the index or HEAD",
            "fix-noop": "exited 1",
            "fix-deletes": "removed from disk",
            "fix-rewrites-history": "HEAD moved",
        }
        for mode, message in cases.items():
            with self.subTest(mode=mode), self.assertRaisesRegex(capture.CaptureError, message):
                self.run_mode(mode)

    def test_credentials_and_ci_variables_do_not_reach_the_example(self) -> None:
        leaked = {"GITHUB_TOKEN": "t", "GH_TOKEN": "t", "DEMO_MEDIA_TOKEN": "t", "GITHUB_ACTIONS": "true"}
        with mock.patch.dict(os.environ, leaked):
            data = self.run_mode()
        # Outside the CI scenes the reporter must not have switched to GitHub mode.
        self.assertIn("LLM001", data["scenes"][0]["stdout"])
        self.assertNotIn("::error", data["scenes"][0]["stdout"])

    def test_transcript_never_contains_a_workflow_command_line(self) -> None:
        text = capture.transcript(self.run_mode())
        self.assertIn("| ::error file=CLAUDE.md", text)
        self.assertEqual(workflow_commands(text), [])
        hostile = capture.quoted("ok\r::error::a\n  ::warning::b\nmid ##[error]c\n")
        self.assertEqual(workflow_commands(hostile), [])
        self.assertNotIn("##[", hostile)
        self.assertTrue(all(line.startswith("    | ") for line in hostile.splitlines()))

    def test_errors_never_print_a_workflow_command_line(self) -> None:
        # The CLI prints "::error ..." in the CI scenes. When a check fails the
        # error quotes that output, and build.py prints the error to the log.
        binary = support.make_fake_cli(self.tmp / "wrong", mode="ci-wrong-exit")
        with self.assertRaises(capture.CaptureError) as raised:
            capture.capture(binary, "0.5.0")
        self.assertIn("::error file=CLAUDE.md", str(raised.exception))
        self.assertEqual(workflow_commands(str(raised.exception)), [])
        printed = io.StringIO()
        with contextlib.redirect_stderr(printed):
            self.assertEqual(build.main(["--binary", str(binary), "--out", str(self.tmp / "out")]), 1)
        self.assertIn("::error file=CLAUDE.md", printed.getvalue())
        self.assertEqual(workflow_commands(printed.getvalue()), [])

    def test_missing_binary(self) -> None:
        with self.assertRaisesRegex(capture.CaptureError, "no llm-lint binary"):
            capture.capture(self.tmp / "absent")


@unittest.skipUnless(os.environ.get("LLM_LINT_DEMO_BINARY"),
                     "real run: set LLM_LINT_DEMO_BINARY to a verified release binary")
class RealBinaryCapture(unittest.TestCase):
    def test_real_release_binary(self) -> None:
        data = capture.capture(Path(os.environ["LLM_LINT_DEMO_BINARY"]),
                               os.environ.get("LLM_LINT_DEMO_VERSION") or None)
        self.assertEqual([s["exit_code"] for s in data["scenes"]], [1, 1, 1, 0, 0])
        self.assertTrue(data["tool"]["stable"])


if __name__ == "__main__":
    unittest.main()
