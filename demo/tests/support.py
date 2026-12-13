"""Shared helpers for the demo tests.

Nothing here talks to the network. Simulated versions come from make_fake_cli,
a small stand-in for the CLI whose output shapes were recorded from v0.5.0;
recorded metadata lives in data/. Tests that use a real release binary are
opt-in and say so in their name.
"""

from __future__ import annotations

import copy
import json
import stat
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
DEMO = HERE.parent
sys.dont_write_bytecode = True
sys.path.insert(0, str(DEMO))

DATA = HERE / "data"
REPO = "JadenRazo/llm-lint"
ARCHIVE = "llm-lint_Linux_x86_64.tar.gz"
SIMULATED_COMMIT = "1111111111111111111111111111111111111111"

FAKE_CLI = r'''#!@PYTHON@
# SIMULATED llm-lint for tests. Not a release and never shown in published media.
import json, os, subprocess, sys

VERSION, MODE, COMMIT = @VERSION@, @MODE@, @COMMIT@
sys.stdout.reconfigure(encoding="utf-8")


def git(*args):
    return subprocess.run(["git", *args], capture_output=True, text=True).stdout


args = sys.argv[1:]
if any(name in os.environ for name in ("GITHUB_TOKEN", "GH_TOKEN", "NODE_AUTH_TOKEN", "DEMO_MEDIA_TOKEN")):
    print("a credential leaked into the example environment", file=sys.stderr)
    sys.exit(2)
if args[:1] == ["version"]:
    if "--short" in args:
        print(VERSION)
    else:
        print(f"llm-lint {VERSION} (commit {COMMIT}, built 2026-01-01T00:00:00Z, go0.0)")
    sys.exit(0)
if MODE == "config-error":
    print("error: could not read .llmlint.yaml", file=sys.stderr)
    sys.exit(2)
if MODE == "stale-baseline":
    sys.exit(3)

tracked = "CLAUDE.md" in git("ls-files").split("\n")
fmt = "human"
if "--format" in args:
    fmt = args[args.index("--format") + 1]
elif os.environ.get("GITHUB_ACTIONS") == "true":
    fmt = "github"
counts = "0 files changed, 0 lines removed, 0 commit messages cleaned, 0 commit lines removed, 0 .gitignore entries added, 1 index entries untracked"
if "--fix-preview" in args:
    print("would fix: " + counts, file=sys.stderr)
    if MODE == "preview-mutates":
        git("rm", "--cached", "-q", "CLAUDE.md")
if "--fix" in args and tracked:
    print("fixed: " + counts, file=sys.stderr)
    if MODE != "fix-noop":
        git("rm", "--cached", "-q", "CLAUDE.md")
        tracked = False
    if MODE == "fix-deletes":
        os.remove("CLAUDE.md")
    if MODE == "fix-rewrites-history":
        git("commit", "-q", "--amend", "-m", "rewritten")

findings = []
if tracked:
    findings.append(("LLM001", "CLAUDE.md committed", "CLAUDE.md"))
    if MODE == "extra-finding":
        findings.append(("LLM006", ".cursorrules / .cursor/ tracked", ".cursorrules"))
report_version = "9.9.9" if MODE == "version-drift" else VERSION

if fmt == "json":
    print(json.dumps({
        "tool": {"name": "llm-lint", "version": report_version},
        "scanned": {"files": 4, "commits": 2, "duration_ms": 1},
        "findings": [{"rule_id": r, "title": t, "severity": "error", "category": "claude",
                      "location": {"kind": "file", "path": p}} for r, t, p in findings],
        "summary": {"error": len(findings), "warning": 0, "info": 0},
    }, indent=2))
elif fmt == "github":
    if MODE == "chatty":
        print("debug: starting scan")
    if MODE != "no-annotation":
        for r, t, p in findings:
            print(f"::error file={p},line=1,col=1,title={r}%3A {t}::{t}.%0A%0ARemediation text.")
    with open(os.environ["GITHUB_STEP_SUMMARY"], "a", encoding="utf-8") as handle:
        handle.write(f"## llm-lint findings\n\nllm-lint v{report_version} scanned 4 files and 2 commits in 1ms.\n\n")
        if findings:
            handle.write("| Rule | Title |\n|---|---|\n")
            for r, t, p in findings:
                handle.write(f"| {r} | {t} |\n\n| File |\n|---|\n| " + chr(96) + p + chr(96) + " |\n")
        else:
            handle.write("No findings.\n")
else:
    print(f"llm-lint {VERSION}  scanned 4 files + 2 commits in 1ms\n")
    for r, t, p in findings:
        if MODE == "respaced":
            print(f"✗  {r} error {t}\n  └── {p}\n      Remediation text.")
        else:
            print(f"✗ {r}  error    {t}\n   └─ {p}\n      Remediation text.")
    if findings:
        print(f"\n{len(findings)} findings  ({len(findings)} errors, 0 warnings, 0 info)")
    else:
        print("no findings")
if MODE == "ci-wrong-exit" and fmt == "github":
    sys.exit(0)
sys.exit(1 if findings else 0)
'''


def make_fake_cli(folder: Path, version: str = "0.5.0", mode: str = "ok") -> Path:
    """Write a simulated llm-lint that behaves like v0.5.0 unless mode says otherwise."""
    folder.mkdir(parents=True, exist_ok=True)
    path = folder / "llm-lint"
    source = (FAKE_CLI.replace("@PYTHON@", sys.executable).replace("@VERSION@", repr(version))
              .replace("@MODE@", repr(mode)).replace("@COMMIT@", repr(SIMULATED_COMMIT)))
    path.write_text(source, encoding="utf-8")
    path.chmod(path.stat().st_mode | stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH)
    return path


def recorded_release() -> dict:
    """Metadata of the real v0.5.0 release, as GitHub returned it."""
    return json.loads((DATA / "release-v0.5.0.json").read_text(encoding="utf-8"))


def simulated_release(tag: str) -> dict:
    """The recorded release relabelled as another tag. Simulated: no such release is implied."""
    release = copy.deepcopy(recorded_release())
    for asset in release["assets"]:
        asset["browser_download_url"] = asset["browser_download_url"].replace(release["tag_name"], tag)
    release["tag_name"] = tag
    return release


def recorded_capture() -> dict:
    """A capture taken from the real v0.5.0 release binary."""
    return json.loads((DATA / "capture-v0.5.0.json").read_text(encoding="utf-8"))
