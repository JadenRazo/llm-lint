#!/usr/bin/env python3
"""Capture the README demo sequence from a real llm-lint binary.

Everything the demo shows comes from this module: it builds a disposable
synthetic Git repository, runs the given binary against it, and checks each
result against behaviour (exit codes, the Git index, file contents) before
anything is rendered. Any surprise raises CaptureError, and nothing is drawn.

The fixture never touches the caller's repository, Git configuration,
credentials or environment: commands run with a minimal, explicit environment
inside a temporary directory that has no remotes and no hooks.
"""

from __future__ import annotations

import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path
from typing import Any
from urllib.parse import unquote

sys.path.insert(0, str(Path(__file__).resolve().parent))

from versions import FIXTURE_VERSION  # noqa: E402

RULE_ID = "LLM001"
TARGET = "CLAUDE.md"
TARGET_BODY = "# Example project notes\n\nSynthetic file for the llm-lint demo.\n"
POLICY = "version: 1\nfix:\n  git_history: none\n"

IDENTITY = {"name": "Example Developer", "email": "developer@example.invalid"}
DATES = ("2026-01-05T09:00:00Z", "2026-01-05T09:05:00Z", "2026-01-05T09:10:00Z")

CMD_SCAN = ["llm-lint", "scan"]
CMD_CI = ["llm-lint", "scan", "--fail-on", "error"]
CMD_PREVIEW = ["llm-lint", "scan", "--fix-preview"]
CMD_FIX = ["llm-lint", "scan", "--fix"]

EXIT_MEANING = {
    2: "internal or configuration error",
    3: "stale baseline",
}
STABLE_VERSION = re.compile(r"^\d+\.\d+\.\d+$")
RULE_PATTERN = re.compile(r"\bLLM\d{3}\b")


class CaptureError(RuntimeError):
    """The binary did not behave the way the demo claims. Do not publish."""


def quoted(text: str) -> str:
    """Captured output, marked so that no line can be read as a workflow command.

    The CI scenes make the CLI print "::error ..." lines. A GitHub runner acts
    on such a line wherever it appears in a log, even indented, so captured
    text is never printed without this prefix.
    """
    lines = text.replace("##[", "# #[").splitlines() or [""]
    return "\n".join(f"    | {line}" for line in lines)


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


class Session:
    """A temporary root with an isolated environment for Git and llm-lint."""

    def __init__(self, binary: Path, root: Path) -> None:
        self.root = root
        self.checks: list[dict[str, str]] = []
        home = root / "home"
        bin_dir = root / "bin"
        self.empty = root / "empty"
        for directory in (home, bin_dir, self.empty):
            directory.mkdir()
        # The demo shows the bare command name, so the binary is resolved from
        # PATH exactly as a developer or a CI step would resolve it.
        name = "llm-lint.exe" if os.name == "nt" else "llm-lint"
        shutil.copy2(binary, bin_dir / name)
        git = shutil.which("git")
        if git is None:
            raise CaptureError("git is required to build the example repository")
        search = [str(bin_dir), str(Path(git).parent)]
        search += [p for p in ("/usr/bin", "/bin") if p not in search and Path(p).is_dir()]
        # Built from nothing rather than inherited: no tokens, no CI variables
        # and no user Git configuration can reach the example.
        self.env = {
            "PATH": os.pathsep.join(search),
            "HOME": str(home),
            "XDG_CONFIG_HOME": str(home / ".config"),
            "GIT_CONFIG_GLOBAL": os.devnull,
            "GIT_CONFIG_SYSTEM": os.devnull,
            "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_TERMINAL_PROMPT": "0",
            "GIT_AUTHOR_NAME": IDENTITY["name"],
            "GIT_AUTHOR_EMAIL": IDENTITY["email"],
            "GIT_COMMITTER_NAME": IDENTITY["name"],
            "GIT_COMMITTER_EMAIL": IDENTITY["email"],
            "TZ": "UTC",
            "LC_ALL": "C.UTF-8",
            "NO_COLOR": "1",
        }
        if os.name == "nt":
            for key in ("SYSTEMROOT", "TEMP", "TMP"):
                if key in os.environ:
                    self.env[key] = os.environ[key]

    def ok(self, name: str, detail: str = "") -> None:
        self.checks.append({"name": name, "detail": detail})

    def run(self, argv: list[str], cwd: Path, extra: dict[str, str] | None = None) -> dict[str, Any]:
        env = dict(self.env)
        if extra:
            env.update(extra)
        try:
            done = subprocess.run(
                argv, cwd=cwd, env=env, stdin=subprocess.DEVNULL,
                capture_output=True, timeout=120, check=False,
            )
        except (OSError, subprocess.TimeoutExpired) as err:
            raise CaptureError(f"could not run {' '.join(argv)}: {err}") from err
        try:
            stdout = done.stdout.decode("utf-8")
            stderr = done.stderr.decode("utf-8")
        except UnicodeDecodeError as err:
            raise CaptureError(f"{' '.join(argv)} printed bytes that are not UTF-8") from err
        return {"argv": argv, "exit_code": done.returncode, "stdout": stdout, "stderr": stderr}

    def git(self, args: list[str], cwd: Path, date: str | None = None) -> str:
        extra = {"GIT_AUTHOR_DATE": date, "GIT_COMMITTER_DATE": date} if date else None
        result = self.run(["git", *args], cwd, extra)
        if result["exit_code"] != 0:
            raise CaptureError(f"git {' '.join(args)} failed: {result['stderr'].strip()}")
        return result["stdout"]

    def tool(self, argv: list[str], cwd: Path, expect: int, extra: dict[str, str] | None = None) -> dict[str, Any]:
        result = self.run(argv, cwd, extra)
        code = result["exit_code"]
        if code != expect:
            meaning = EXIT_MEANING.get(code, "unexpected status")
            raise CaptureError(
                f"{' '.join(argv)} exited {code} ({meaning}); the demo expects {expect}.\n"
                f"stdout:\n{quoted(result['stdout'])}\nstderr:\n{quoted(result['stderr'])}"
            )
        return result


def snapshot(session: Session, repo: Path) -> dict[str, Any]:
    files = {}
    for path in sorted(repo.rglob("*")):
        if ".git" in path.relative_to(repo).parts or not path.is_file():
            continue
        files[path.relative_to(repo).as_posix()] = sha256_file(path)
    return {
        "head": session.git(["rev-parse", "HEAD"], repo).strip(),
        "index": session.git(["ls-files", "--stage"], repo),
        "status": session.git(["status", "--porcelain=v1"], repo),
        "files": files,
    }


def build_fixture(session: Session) -> Path:
    repo = session.root / "work"
    repo.mkdir()
    session.git(["init", "--quiet", "--initial-branch=main", f"--template={session.empty}"], repo)
    session.git(["config", "core.hooksPath", str(session.empty)], repo)
    session.git(["config", "commit.gpgsign", "false"], repo)
    (repo / ".llmlint.yaml").write_text(POLICY, encoding="utf-8", newline="\n")
    (repo / "README.md").write_text("# Example repository\n", encoding="utf-8", newline="\n")
    (repo / TARGET).write_text(TARGET_BODY, encoding="utf-8", newline="\n")
    session.git(["add", ".llmlint.yaml", "README.md", TARGET], repo)
    session.git(["commit", "--quiet", "-m", "chore: add project files"], repo, DATES[0])
    # The ignore entry arrives after the file was committed, which is the case
    # the demo explains: Git keeps tracking a file that .gitignore now matches.
    (repo / ".gitignore").write_text(f"{TARGET}\n", encoding="utf-8", newline="\n")
    session.git(["add", ".gitignore"], repo)
    session.git(["commit", "--quiet", "-m", "chore: ignore local notes"], repo, DATES[1])

    if session.git(["remote"], repo).strip():
        raise CaptureError("the example repository must not have a remote")
    tracked = session.git(["ls-files"], repo).split("\n")
    if TARGET not in tracked:
        raise CaptureError(f"{TARGET} should still be tracked in the example repository")
    ignored = session.run(["git", "check-ignore", "--quiet", "--no-index", TARGET], repo)
    if ignored["exit_code"] != 0:
        raise CaptureError(f".gitignore should match {TARGET} in the example repository")
    session.ok("fixture", f"{TARGET} is tracked and matched by .gitignore; no remotes, no hooks")
    return repo


def fresh_checkout(session: Session, source: Path, commit: str, name: str) -> Path:
    """A clean checkout of one commit, fetched the way a CI job fetches it."""
    target = session.root / name
    target.mkdir()
    session.git(["init", "--quiet", "--initial-branch=main", f"--template={session.empty}"], target)
    session.git(["config", "core.hooksPath", str(session.empty)], target)
    session.git(["fetch", "--quiet", "--no-tags", str(source), commit], target)
    session.git(["checkout", "--quiet", "--detach", "FETCH_HEAD"], target)
    if session.git(["rev-parse", "HEAD"], target).strip() != commit:
        raise CaptureError(f"the CI checkout is not at {commit}")
    if session.git(["remote"], target).strip():
        raise CaptureError("the CI checkout must not have a remote")
    return target


def scan_json(session: Session, cwd: Path, expect: int, extra_args: list[str] | None = None,
              env: dict[str, str] | None = None) -> dict[str, Any]:
    argv = ["llm-lint", "scan", "--format", "json", *(extra_args or [])]
    result = session.tool(argv, cwd, expect, env)
    try:
        data = json.loads(result["stdout"])
        findings = [
            {
                "rule_id": item["rule_id"],
                "severity": item["severity"],
                "title": item["title"],
                "kind": item["location"]["kind"],
                "path": item["location"].get("path", ""),
            }
            for item in data["findings"]
        ]
        summary = {key: int(data["summary"][key]) for key in ("error", "warning", "info")}
        version = str(data["tool"]["version"])
    except (ValueError, KeyError, TypeError) as err:
        raise CaptureError(f"{' '.join(argv)} did not print the expected JSON report: {err!r}") from err
    return {"version": version, "findings": findings, "summary": summary}


def expect_single_finding(report: dict[str, Any], where: str) -> dict[str, str]:
    wanted = {"rule_id": RULE_ID, "severity": "error", "kind": "file", "path": TARGET}
    findings = report["findings"]
    if len(findings) != 1 or any(findings[0][key] != value for key, value in wanted.items()):
        raise CaptureError(f"{where}: expected exactly one {RULE_ID} error on {TARGET}, got {findings}")
    if report["summary"] != {"error": 1, "warning": 0, "info": 0}:
        raise CaptureError(f"{where}: unexpected summary {report['summary']}")
    return findings[0]


def expect_clean(report: dict[str, Any], where: str) -> None:
    if report["findings"] or any(report["summary"].values()):
        raise CaptureError(f"{where}: expected a clean scan, got {report['findings']}")


def finding_lines(stdout: str, where: str) -> list[str]:
    """The finding and its location, verbatim, found by content not by column."""
    lines = stdout.splitlines()
    matches = [i for i, line in enumerate(lines) if RULE_ID in line.split() and "error" in line.split()]
    if len(matches) != 1:
        raise CaptureError(f"{where}: expected one {RULE_ID} line in the terminal report:\n{quoted(stdout)}")
    others = {rule for rule in RULE_PATTERN.findall(stdout) if rule != RULE_ID}
    if others:
        raise CaptureError(f"{where}: unexpected rules in the terminal report: {sorted(others)}")
    for line in lines[matches[0] + 1:]:
        words = line.split()
        if not words:
            break
        if words[-1] == TARGET and len(words) <= 2:
            return [lines[matches[0]].rstrip(), line.rstrip()]
    raise CaptureError(f"{where}: the terminal report does not name {TARGET} under {RULE_ID}:\n{quoted(stdout)}")


def line_with(text: str, needle: str, where: str) -> str:
    matches = [line.strip() for line in text.splitlines() if needle in line.lower()]
    if len(matches) != 1:
        raise CaptureError(f"{where}: expected one line containing {needle!r}:\n{quoted(text)}")
    return matches[0]


def fix_summary(stderr: str, verb: str, where: str) -> dict[str, Any]:
    """Parse 'fixed: 1 index entries untracked, ...' into counted items."""
    lines = [line.strip() for line in stderr.splitlines() if line.strip().lower().startswith(verb)]
    if len(lines) != 1:
        raise CaptureError(f"{where}: expected one '{verb}' summary on stderr:\n{quoted(stderr)}")
    prefix, _, rest = lines[0].partition(":")
    items = []
    for part in rest.split(","):
        match = re.fullmatch(r"\s*(\d+)\s+(.+?)\s*", part)
        if not match:
            raise CaptureError(f"{where}: could not read the fix summary item {part!r}")
        items.append({"count": int(match.group(1)), "label": match.group(2)})
    changed = [item for item in items if item["count"]]
    if [item["count"] for item in changed] != [1] or "index" not in changed[0]["label"]:
        raise CaptureError(f"{where}: expected exactly one untracked index entry, got {lines[0]!r}")
    shown = ", ".join(f"{item['count']} {item['label']}" for item in changed)
    omitted = len(items) - len(changed)
    display = f"{prefix}: {'… ' if omitted else ''}{shown}"
    return {"line": lines[0], "prefix": prefix, "items": items, "display": display}


def unescape(value: str) -> str:
    return unquote(value)


def parse_annotations(stdout: str, where: str) -> list[dict[str, str]]:
    """Read GitHub workflow commands from captured stdout. Nothing is echoed."""
    annotations = []
    for line in stdout.splitlines():
        if not line.strip():
            continue
        match = re.fullmatch(r"::(error|warning|notice)(?: ([^:]*(?::(?!:)[^:]*)*))?::(.*)", line)
        if not match:
            raise CaptureError(f"{where}: unexpected output from the GitHub reporter: {line[:120]!r}")
        props = {}
        for pair in (match.group(2) or "").split(","):
            key, sep, value = pair.partition("=")
            if sep:
                props[key.strip()] = unescape(value)
        annotations.append({
            "level": match.group(1),
            "file": props.get("file", ""),
            "title": props.get("title", ""),
            "message": unescape(match.group(3)),
        })
    return annotations


def ci_run(session: Session, checkout: Path, expect: int, name: str) -> dict[str, Any]:
    """Run the CI command with the GitHub reporter and a temporary step summary."""
    summary_file = session.root / f"{name}-step-summary.md"
    summary_file.write_text("", encoding="utf-8")
    env = {"CI": "true", "GITHUB_ACTIONS": "true", "GITHUB_STEP_SUMMARY": str(summary_file)}
    result = session.tool(CMD_CI, checkout, expect, env)
    result["step_summary"] = summary_file.read_text(encoding="utf-8")
    result["annotations"] = parse_annotations(result["stdout"], name)
    if not result["step_summary"].strip():
        raise CaptureError(f"{name}: the GitHub reporter wrote no step summary")
    result["report"] = scan_json(session, checkout, expect, ["--fail-on", "error"], {"CI": "true"})
    return result


def version_info(session: Session, expect_version: str | None) -> dict[str, str]:
    short = session.tool(["llm-lint", "version", "--short"], session.root, 0)["stdout"].strip()
    full = session.tool(["llm-lint", "version"], session.root, 0)["stdout"].strip()
    if expect_version is not None and short != expect_version:
        raise CaptureError(f"the binary reports version {short!r}, expected {expect_version!r}")
    commit = re.search(r"commit ([0-9a-f]{7,40})", full)
    return {
        "version": short,
        "version_output": full,
        "commit": commit.group(1) if commit else "",
        "stable": bool(STABLE_VERSION.match(short)),
    }


def capture(binary: Path, expect_version: str | None = None) -> dict[str, Any]:
    """Run the five scenes and return the verified sequence."""
    binary = binary.resolve()
    if not binary.is_file():
        raise CaptureError(f"no llm-lint binary at {binary}")
    with tempfile.TemporaryDirectory(prefix="llm-lint-demo-") as tmp:
        session = Session(binary, Path(tmp))
        tool = version_info(session, expect_version)
        tool["binary_sha256"] = sha256_file(binary)
        repo = build_fixture(session)
        failing = session.git(["rev-parse", "HEAD"], repo).strip()
        target_hash = sha256_file(repo / TARGET)
        versions = set()

        # Scene 1: a developer runs the check by hand.
        before = snapshot(session, repo)
        scan = session.tool(CMD_SCAN, repo, 1)
        scan_report = scan_json(session, repo, 1)
        finding = expect_single_finding(scan_report, "scan")
        versions.add(scan_report["version"])
        scan_lines = finding_lines(scan["stdout"], "scan")
        if snapshot(session, repo) != before:
            raise CaptureError("scan: a read-only scan changed the example repository")
        session.ok("scan", f"exit 1; one {RULE_ID} error on {TARGET}; repository unchanged")

        # Scene 2: the same commit in a clean CI checkout.
        ci_fail_dir = fresh_checkout(session, repo, failing, "ci-failing")
        ci_fail = ci_run(session, ci_fail_dir, 1, "ci-failing")
        expect_single_finding(ci_fail["report"], "ci-failing")
        versions.add(ci_fail["report"]["version"])
        notes = ci_fail["annotations"]
        if len(notes) != 1 or notes[0]["level"] != "error" or notes[0]["file"] != TARGET \
                or RULE_ID not in notes[0]["title"]:
            raise CaptureError(f"ci-failing: expected one error annotation for {RULE_ID} on {TARGET}, got {notes}")
        if RULE_ID not in ci_fail["step_summary"] or TARGET not in ci_fail["step_summary"]:
            raise CaptureError("ci-failing: the step summary does not report the finding")
        if ci_fail["report"]["findings"] != scan_report["findings"]:
            raise CaptureError("the CI scan and the local scan disagree about the findings")
        session.ok("ci-failing", "exit 1; one error annotation and a step summary; same finding as the local scan")

        # Scene 3: preview the fix. Nothing may change.
        preview = session.tool(CMD_PREVIEW, repo, 1)
        preview_summary = fix_summary(preview["stderr"], "would", "fix-preview")
        preview_lines = finding_lines(preview["stdout"], "fix-preview")
        if snapshot(session, repo) != before:
            raise CaptureError("fix-preview: the preview changed files, the index or HEAD")
        session.ok("fix-preview", "exit 1; working files, index and HEAD unchanged")

        # Scene 4: apply the fix once, in the disposable repository only.
        fix = session.tool(CMD_FIX, repo, 0)
        fixed_summary = fix_summary(fix["stderr"], "fixed", "fix")
        if [(i["count"], i["label"]) for i in fixed_summary["items"]] != \
                [(i["count"], i["label"]) for i in preview_summary["items"]]:
            raise CaptureError("fix: the applied changes differ from the preview")
        clean_line = line_with(fix["stdout"], "no findings", "fix")
        after = snapshot(session, repo)
        tracked = session.git(["ls-files"], repo).split("\n")
        if TARGET in tracked:
            raise CaptureError(f"fix: {TARGET} is still in the index")
        if after["files"].get(TARGET) != target_hash:
            raise CaptureError(f"fix: {TARGET} was removed from disk or its contents changed")
        untouched = {k: v for k, v in before["files"].items() if k != ".gitignore"}
        if {k: v for k, v in after["files"].items() if k != ".gitignore"} != untouched:
            raise CaptureError("fix: files other than .gitignore changed on disk")
        if after["head"] != failing:
            raise CaptureError("fix: HEAD moved; history must not be rewritten")
        post_fix = scan_json(session, repo, 0)
        expect_clean(post_fix, "fix")
        versions.add(post_fix["version"])
        # The developer commits the change; the tool does not.
        session.git(["add", "--update"], repo)
        session.git(["commit", "--quiet", "-m", f"chore: stop tracking {TARGET}"], repo, DATES[2])
        fixed = session.git(["rev-parse", "HEAD"], repo).strip()
        if session.git(["rev-parse", "HEAD~1"], repo).strip() != failing:
            raise CaptureError("fix: the new commit is not a child of the scanned commit")
        if session.git(["status", "--porcelain=v1"], repo).strip():
            raise CaptureError("fix: the example repository is not clean after the commit")
        if sha256_file(repo / TARGET) != target_hash:
            raise CaptureError(f"fix: {TARGET} changed on disk during the commit")
        session.ok("fix", f"exit 0; {TARGET} left the index, same contents on disk; scan clean; "
                          "history not rewritten; change committed in the example repository")

        # Scene 5: the identical CI command on a fresh checkout of the fix.
        ci_pass_dir = fresh_checkout(session, repo, fixed, "ci-fixed")
        if (ci_pass_dir / TARGET).exists():
            raise CaptureError(f"ci-fixed: {TARGET} is present in a fresh checkout of the fix")
        ci_pass = ci_run(session, ci_pass_dir, 0, "ci-fixed")
        expect_clean(ci_pass["report"], "ci-fixed")
        versions.add(ci_pass["report"]["version"])
        if ci_pass["annotations"]:
            raise CaptureError(f"ci-fixed: unexpected annotations {ci_pass['annotations']}")
        if RULE_PATTERN.search(ci_pass["step_summary"]):
            raise CaptureError("ci-fixed: the step summary still reports a rule")
        pass_line = line_with(ci_pass["step_summary"], "no findings", "ci-fixed")
        session.ok("ci-fixed", "exit 0; no annotations; clean step summary on a fresh checkout")

        if versions != {tool["version"]}:
            raise CaptureError(f"reports name versions {sorted(versions)}, the binary says {tool['version']}")
        session.ok("version", f"every report names {tool['version']}")

        def scene(scene_id: str, surface: str, result: dict[str, Any], display: dict[str, Any],
                  where: str) -> dict[str, Any]:
            entry = {
                "id": scene_id,
                "surface": surface,
                "where": where,
                "command": " ".join(result["argv"]),
                "exit_code": result["exit_code"],
                "display": display,
                "stdout": result["stdout"],
                "stderr": result["stderr"],
            }
            if "step_summary" in result:
                entry["step_summary"] = result["step_summary"]
            return entry

        note = notes[0]
        return {
            "schema": 1,
            "fixture_version": FIXTURE_VERSION,
            "tool": tool,
            "example": {
                "rule_id": RULE_ID,
                "path": TARGET,
                "title": finding["title"],
                "scanned_commit": failing,
                "fixed_commit": fixed,
            },
            "scenes": [
                scene("scan", "terminal", scan, {"finding": scan_lines}, "developer working copy"),
                scene("ci-failing", "ci", ci_fail,
                      {"level": note["level"], "file": note["file"], "title": note["title"]},
                      f"fresh checkout of {failing[:7]}"),
                scene("fix-preview", "terminal", preview,
                      {"finding": preview_lines, "summary": preview_summary["display"]},
                      "developer working copy"),
                scene("fix", "terminal", fix,
                      {"summary": fixed_summary["display"], "result": clean_line},
                      "developer working copy"),
                scene("ci-fixed", "ci", ci_pass, {"result": pass_line}, f"fresh checkout of {fixed[:7]}"),
            ],
            "checks": session.checks,
        }


def transcript(data: dict[str, Any]) -> str:
    """The exact commands and output behind the media, as plain text."""
    out = [
        "llm-lint demo transcript",
        f"binary: {data['tool']['version_output']}",
        f"binary sha256: {data['tool']['binary_sha256']}",
        f"fixture version: {data['fixture_version']}",
        "repository: disposable synthetic example, no remotes, no hooks",
        "",
    ]
    for number, item in enumerate(data["scenes"], 1):
        out.append(f"--- scene {number}: {item['id']} ({item['surface']}, {item['where']})")
        out.append(f"$ {item['command']}")
        out.append(f"[exit {item['exit_code']}]")
        for name in ("stdout", "stderr", "step_summary"):
            if name in item:
                body = item[name].rstrip("\n")
                out.append(f"[{name}]" + ("" if body else " (empty)"))
                if body:
                    out.append(quoted(body))
        out.append("")
    out.append("--- checks")
    out.extend(f"ok  {check['name']}: {check['detail']}" for check in data["checks"])
    return "\n".join(out) + "\n"
