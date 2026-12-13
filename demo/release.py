#!/usr/bin/env python3
"""Find, download and verify the llm-lint release that the demo shows.

The demo only ever runs a binary that came out of a published, stable GitHub
release of this repository: the tagged archive for this platform, checked
against the release's checksums.txt, whose cosign signature must name this
repository's release workflow at that tag. Nothing here installs a floating
"latest" package or reuses a cached build.

    python3 demo/release.py decide --npm-sync in-sync   # what should happen now
    python3 demo/release.py latest                      # the latest stable tag
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import platform
import re
import shutil
import subprocess
import sys
import tarfile
import urllib.error
import urllib.request
from pathlib import Path
from typing import Any, Callable

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))

from versions import FIXTURE_VERSION, RENDERER_VERSION  # noqa: E402

DEFAULT_REPO = "JadenRazo/llm-lint"
MEDIA_BRANCH = "demo-media"
MANIFEST_PATH = "demo/manifest.json"
OIDC_ISSUER = "https://token.actions.githubusercontent.com"
# \Z, not $: a trailing newline must not match. Bounded so int() cannot overflow.
STABLE_TAG = re.compile(r"^v([0-9]{1,9})\.([0-9]{1,9})\.([0-9]{1,9})\Z")
ARCHIVE_NAME = re.compile(r"^llm-lint_(Linux|Darwin)_(x86_64|arm64)\.tar\.gz\Z")
COUNTER = re.compile(r"^[0-9]{1,9}\Z")
CHECKSUM_LINE = re.compile(r"^([0-9a-f]{64})\s+\*?(.+?)\s*$")
SIGNED = ("checksums.txt", "checksums.txt.bundle")
MAX_DOWNLOAD_BYTES = 64 * 1024 * 1024
MAX_BINARY_BYTES = 128 * 1024 * 1024
USER_AGENT = "llm-lint-demo-media"


class ReleaseError(RuntimeError):
    """The release could not be verified. Do not publish."""


class NotReady(RuntimeError):
    """The release exists but must not be shown yet. Try again later."""


def log_safe(text: object) -> str:
    """Make text safe to print in a GitHub Actions log.

    The runner acts on a line that starts with "::" (ignoring leading spaces)
    and on "##[" anywhere in a line, and captured CLI output contains "::"
    lines by design.
    """
    lines = []
    for line in str(text).replace("##[", "# #[").splitlines() or [""]:
        lines.append(f"| {line}" if line.lstrip().startswith("::") else line)
    return "\n".join(lines)


def newer_tooling(manifest: dict[str, Any]) -> bool:
    """True when the published media came from a later fixture or renderer than this code."""
    theirs = (manifest.get("fixture_version"), manifest.get("renderer_version"))
    if not all(isinstance(value, str) and COUNTER.match(value) for value in theirs):
        return False
    return int(theirs[0]) > int(FIXTURE_VERSION) or int(theirs[1]) > int(RENDERER_VERSION)


def keep_published(manifest: Any, tag: str, allow_downgrade: bool = False) -> str | None:
    """Why media for tag must not replace the demo that manifest describes, or None.

    Checked twice: when deciding what to do, and again by the publisher against
    the branch tip, because a re-run of only the publish job skips the first.
    """
    source = manifest.get("source") if isinstance(manifest, dict) else None
    shown = source.get("tag") if isinstance(source, dict) else None
    if not isinstance(shown, str) or not STABLE_TAG.match(shown):
        return None
    if newer_tooling(manifest):
        # A re-run of an old workflow run executes old code. It must not
        # replace media drawn by a later fixture or renderer.
        return "the published demo was built by newer demo tooling than this run"
    if version_key(shown) > version_key(tag) and not allow_downgrade:
        return f"the published demo shows {shown}, newer than {tag}"
    return None


def version_key(tag: str) -> tuple[int, int, int]:
    match = STABLE_TAG.match(tag)
    if not match:
        raise ReleaseError(f"{tag!r} is not a stable vX.Y.Z tag")
    return tuple(int(part) for part in match.groups())  # type: ignore[return-value]


def platform_archive() -> str:
    """The goreleaser archive name for the machine running the demo."""
    system = {"Linux": "Linux", "Darwin": "Darwin"}.get(platform.system())
    arch = {"x86_64": "x86_64", "amd64": "x86_64", "aarch64": "arm64", "arm64": "arm64"}.get(
        platform.machine().lower()
    )
    if not system or not arch:
        raise ReleaseError(f"no release archive for {platform.system()} {platform.machine()}")
    return f"llm-lint_{system}_{arch}.tar.gz"


def signer_identity(repo: str, tag: str) -> str:
    return f"https://github.com/{repo}/.github/workflows/release.yml@refs/tags/{tag}"


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


class GitHub:
    """The few read-only GitHub API calls the demo needs."""

    def __init__(self, repo: str, token: str | None = None) -> None:
        self.repo = repo
        self.token = token

    def _get(self, path: str, accept: str = "application/vnd.github+json") -> bytes | None:
        request = urllib.request.Request(f"https://api.github.com/repos/{self.repo}/{path}")
        request.add_header("Accept", accept)
        request.add_header("User-Agent", USER_AGENT)
        request.add_header("X-GitHub-Api-Version", "2022-11-28")
        if self.token:
            request.add_header("Authorization", f"Bearer {self.token}")
        try:
            with urllib.request.urlopen(request, timeout=60) as response:
                return response.read(MAX_DOWNLOAD_BYTES)
        except urllib.error.HTTPError as err:
            if err.code == 404:
                return None
            raise ReleaseError(f"GitHub API returned {err.code} for {path}") from err
        except (urllib.error.URLError, TimeoutError) as err:
            raise ReleaseError(f"could not reach the GitHub API for {path}: {err}") from err

    def _json(self, path: str) -> Any:
        body = self._get(path)
        return None if body is None else json.loads(body)

    def latest_release(self) -> dict[str, Any] | None:
        # /releases/latest never returns a draft or a prerelease.
        return self._json("releases/latest")

    def release(self, tag: str) -> dict[str, Any] | None:
        return self._json(f"releases/tags/{tag}")

    def tag_commit(self, tag: str) -> str:
        body = self._get(f"commits/{tag}", "application/vnd.github.sha")
        if body is None:
            raise ReleaseError(f"tag {tag} does not resolve to a commit in {self.repo}")
        return body.decode("ascii").strip()

    def published_manifest(self, branch: str = MEDIA_BRANCH) -> dict[str, Any] | None:
        body = self._get(f"contents/{MANIFEST_PATH}?ref={branch}", "application/vnd.github.raw+json")
        if body is None:
            return None
        try:
            manifest = json.loads(body)
        except (ValueError, RecursionError):
            return {}
        return manifest if isinstance(manifest, dict) else {}


def http_download(url: str, target: Path) -> None:
    """Download a public release asset. No credentials are sent."""
    request = urllib.request.Request(url, headers={"User-Agent": USER_AGENT})
    try:
        with urllib.request.urlopen(request, timeout=120) as response, target.open("wb") as handle:
            remaining = MAX_DOWNLOAD_BYTES
            while True:
                chunk = response.read(1 << 20)
                if not chunk:
                    break
                remaining -= len(chunk)
                if remaining < 0:
                    raise ReleaseError(f"{url} is larger than {MAX_DOWNLOAD_BYTES} bytes")
                handle.write(chunk)
    except (urllib.error.URLError, TimeoutError) as err:
        raise ReleaseError(f"could not download {url}: {err}") from err


def inspect_release(release: dict[str, Any], repo: str, archive: str) -> dict[str, Any]:
    """Accept only a published stable release of this repository with its assets in place."""
    tag = str(release.get("tag_name", ""))
    if release.get("draft"):
        raise NotReady(f"{tag} is a draft")
    if release.get("prerelease") or not STABLE_TAG.match(tag):
        raise NotReady(f"{tag!r} is not a stable release")
    if not release.get("published_at"):
        raise NotReady(f"{tag} has not been published")
    assets = {str(asset.get("name")): asset for asset in release.get("assets") or []}
    urls = {}
    for name in (*SIGNED, archive):
        asset = assets.get(name)
        if asset is None or asset.get("state") != "uploaded":
            raise NotReady(f"{tag} does not have {name} yet")
        expected = f"https://github.com/{repo}/releases/download/{tag}/{name}"
        url = str(asset.get("browser_download_url", ""))
        if url.lower() != expected.lower():
            raise ReleaseError(f"{name} of {tag} is not served from {repo}: {url!r}")
        urls[name] = url
    digests = {}
    for name, asset in assets.items():
        digest = str(asset.get("digest") or "")
        if digest.startswith("sha256:"):
            digests[name] = digest[len("sha256:"):]
    return {"tag": tag, "version": tag[1:], "urls": urls, "digests": digests, "assets": sorted(assets)}


def decide(release: dict[str, Any] | None, manifest: dict[str, Any] | None, *, repo: str, archive: str,
           npm_sync: str, allow_downgrade: bool = False) -> dict[str, str]:
    """Compare the latest stable release with the published demo.

    action is "publish" (render and publish this tag), "none" (the published
    demo already shows it) or "skip" (not ready; leave the published demo alone).
    """
    if release is None:
        return {"action": "skip", "tag": "", "reason": "the repository has no published stable release"}
    try:
        candidate = inspect_release(release, repo, archive)
    except NotReady as err:
        return {"action": "skip", "tag": "", "reason": str(err)}
    tag = candidate["tag"]
    if npm_sync != "in-sync":
        return {"action": "skip", "tag": tag,
                "reason": f"npm does not serve {candidate['version']} as latest yet"}
    source = (manifest or {}).get("source")
    shown = source.get("tag") if isinstance(source, dict) else None
    if manifest is None:
        return {"action": "publish", "tag": tag, "reason": "no demo has been published yet"}
    if not isinstance(shown, str) or not STABLE_TAG.match(shown):
        return {"action": "publish", "tag": tag, "reason": "the published manifest is unreadable"}
    keep = keep_published(manifest, tag, allow_downgrade)
    if keep:
        return {"action": "skip", "tag": tag, "reason": keep}
    if shown != tag:
        return {"action": "publish", "tag": tag, "reason": f"the published demo shows {shown}"}
    if manifest.get("fixture_version") != FIXTURE_VERSION or manifest.get("renderer_version") != RENDERER_VERSION:
        return {"action": "publish", "tag": tag, "reason": "the fixture or renderer version changed"}
    # Values from the published manifest are compared, never echoed: the branch
    # is not a trusted input.
    published_archive = source.get("archive")
    if not isinstance(published_archive, str) or published_archive not in candidate["assets"]:
        return {"action": "publish", "tag": tag, "reason": "the published manifest names no archive of this release"}
    current = candidate["digests"].get(published_archive)
    if current is not None and current != source.get("archive_sha256"):
        return {"action": "publish", "tag": tag,
                "reason": f"an archive of {tag} no longer matches the published manifest"}
    return {"action": "none", "tag": tag, "reason": f"the published demo already shows {tag}"}


def read_checksums(path: Path) -> dict[str, str]:
    sums = {}
    for line in path.read_text(encoding="utf-8").splitlines():
        match = CHECKSUM_LINE.match(line)
        if match:
            sums[match.group(2)] = match.group(1)
    return sums


def verify_signature(cosign: str, folder: Path, repo: str, tag: str) -> None:
    command = [
        cosign, "verify-blob",
        "--bundle", str(folder / "checksums.txt.bundle"),
        "--certificate-identity", signer_identity(repo, tag),
        "--certificate-oidc-issuer", OIDC_ISSUER,
        str(folder / "checksums.txt"),
    ]
    try:
        done = subprocess.run(command, capture_output=True, text=True, timeout=300, check=False)
    except (OSError, subprocess.TimeoutExpired) as err:
        raise ReleaseError(f"could not run cosign: {err}") from err
    if done.returncode != 0:
        raise ReleaseError(
            f"checksums.txt of {tag} is not signed by {signer_identity(repo, tag)}:\n{done.stderr.strip()}"
        )


def extract_binary(archive: Path, target: Path) -> None:
    """Copy out the one regular file named llm-lint. Nothing else is unpacked."""
    try:
        with tarfile.open(archive, "r:gz") as tar:
            members = [m for m in tar.getmembers() if m.name in ("llm-lint", "./llm-lint")]
            if len(members) != 1 or not members[0].isreg():
                raise ReleaseError(f"{archive.name} does not contain exactly one llm-lint binary")
            if members[0].size > MAX_BINARY_BYTES:
                raise ReleaseError(f"the binary in {archive.name} is implausibly large")
            source = tar.extractfile(members[0])
            assert source is not None
            with source, target.open("wb") as handle:
                shutil.copyfileobj(source, handle)
    except (tarfile.TarError, EOFError, OSError) as err:
        raise ReleaseError(f"{archive.name} is not a readable release archive: {err}") from err
    target.chmod(0o755)


def fetch(candidate: dict[str, Any], repo: str, dest: Path, *, archive: str, cosign: str | None = None,
          skip_signature: bool = False,
          download: Callable[[str, Path], None] = http_download) -> dict[str, str]:
    """Download the tagged archive into dest and return the verified binary."""
    tag = candidate["tag"]
    assets = dest / "assets"
    assets.mkdir(parents=True)
    for name in (*SIGNED, archive):
        download(candidate["urls"][name], assets / name)

    actual = sha256_file(assets / archive)
    listed = read_checksums(assets / "checksums.txt").get(archive)
    if listed is None:
        raise ReleaseError(f"checksums.txt of {tag} does not list {archive}")
    if listed != actual:
        raise ReleaseError(f"{archive} of {tag} has sha256 {actual}, checksums.txt says {listed}")
    for name in (*SIGNED, archive):
        advertised = candidate["digests"].get(name)
        if advertised and advertised != sha256_file(assets / name):
            raise ReleaseError(f"{name} of {tag} does not match the digest GitHub reports for it")

    if skip_signature:
        signature = "not verified"
    else:
        cosign = cosign or shutil.which("cosign")
        if cosign is None:
            raise ReleaseError(
                "cosign is required to verify the release signature "
                "(install it, or pass --skip-signature for a local preview that cannot be published)"
            )
        verify_signature(cosign, assets, repo, tag)
        signature = "verified"

    binary_dir = dest / "bin"
    binary_dir.mkdir()
    binary = binary_dir / "llm-lint"
    extract_binary(assets / archive, binary)
    return {"binary": str(binary), "archive": archive, "archive_sha256": actual, "signature": signature}


def resolve(client: GitHub, repo: str, archive: str, tag: str | None = None) -> dict[str, Any]:
    """The release to demonstrate: a given tag, or the latest stable one."""
    release = client.release(tag) if tag else client.latest_release()
    if release is None:
        raise ReleaseError(f"{repo} has no published release {tag or '(latest)'}")
    try:
        candidate = inspect_release(release, repo, archive)
    except NotReady as err:
        failure = ReleaseError(f"not ready: {err}")
        failure.tag = release.get("tag_name")  # type: ignore[attr-defined]
        raise failure from err
    candidate["commit"] = client.tag_commit(candidate["tag"])
    return candidate


def fetch_verified(repo: str, dest: Path, *, tag: str | None = None, cosign: str | None = None,
                   skip_signature: bool = False) -> dict[str, str]:
    """Resolve, download and verify a release; describe the result in dest/source.json."""
    archive = platform_archive()
    client = GitHub(repo, token_from_env())
    candidate = resolve(client, repo, archive, tag)
    fetched = fetch(candidate, repo, dest, archive=archive, cosign=cosign, skip_signature=skip_signature)
    source = {
        "tag": candidate["tag"],
        "version": candidate["version"],
        "commit": candidate["commit"],
        "archive": fetched["archive"],
        "archive_sha256": fetched["archive_sha256"],
        "binary_sha256": sha256_file(Path(fetched["binary"])),
        "signature": fetched["signature"],
    }
    (dest / "source.json").write_text(json.dumps(source, indent=2) + "\n", encoding="utf-8")
    return {**source, "binary": fetched["binary"]}


def load_verified(folder: Path) -> dict[str, str]:
    """Read back what fetch_verified wrote, and make sure the binary is still the same file."""
    try:
        source = json.loads((folder / "source.json").read_text(encoding="utf-8"))
        binary = folder / "bin" / "llm-lint"
        if not STABLE_TAG.match(source["tag"]) or sha256_file(binary) != source["binary_sha256"]:
            raise ReleaseError(f"{folder} does not hold the binary its source.json describes")
    except (OSError, ValueError, KeyError, TypeError) as err:
        raise ReleaseError(f"{folder} is not a verified release download: {err!r}") from err
    return {**source, "binary": str(binary)}


def token_from_env() -> str | None:
    return os.environ.get("GH_TOKEN") or os.environ.get("GITHUB_TOKEN") or None


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    commands = parser.add_subparsers(dest="command", required=True)
    fetcher = commands.add_parser("fetch", help="download and verify a release into a directory")
    fetcher.add_argument("--repo", default=os.environ.get("GITHUB_REPOSITORY") or DEFAULT_REPO)
    fetcher.add_argument("--tag", help="release tag (default: the latest stable release)")
    fetcher.add_argument("--out", required=True, help="empty or new directory for the binary and source.json")
    fetcher.add_argument("--cosign", help="cosign executable (default: from PATH)")
    fetcher.add_argument("--skip-signature", action="store_true", help="local preview only")
    for name in ("decide", "latest"):
        sub = commands.add_parser(name)
        sub.add_argument("--repo", default=os.environ.get("GITHUB_REPOSITORY") or DEFAULT_REPO)
        sub.add_argument("--archive", default=None, help="release archive to require (default: this platform's)")
        if name == "decide":
            sub.add_argument("--npm-sync", required=True, choices=("in-sync", "skew"),
                             help="result of npm/scripts/check-release-sync.mjs")
            sub.add_argument("--allow-downgrade", action="store_true",
                             help="replace a published demo that shows a newer release")
            sub.add_argument("--expect-tag", help="skip if the latest release is no longer this tag "
                                                  "(the tag npm was checked against)")
            sub.add_argument("--branch", default=MEDIA_BRANCH)
            sub.add_argument("--github-output", help="append action, tag and reason to this file")
    args = parser.parse_args(argv)
    try:
        if args.command == "fetch":
            source = fetch_verified(args.repo, Path(args.out), tag=args.tag, cosign=args.cosign,
                                    skip_signature=args.skip_signature)
            print(f"verified {source['tag']} ({source['archive']}, signature {source['signature']})")
            return 0
        archive = args.archive or platform_archive()
        client = GitHub(args.repo, token_from_env())
        if args.command == "latest":
            print(resolve(client, args.repo, archive)["tag"])
            return 0
        decision = decide(client.latest_release(), client.published_manifest(args.branch), repo=args.repo,
                          archive=archive, npm_sync=args.npm_sync, allow_downgrade=args.allow_downgrade)
    except ReleaseError as err:
        print(log_safe(f"release check failed: {err}"), file=sys.stderr)
        return 1
    if args.expect_tag and decision["action"] == "publish" and decision["tag"] != args.expect_tag:
        decision = {"action": "skip", "tag": decision["tag"],
                    "reason": "the latest release changed while npm was being checked; the next run picks it up"}
    print(json.dumps(decision, indent=2))
    if args.github_output:
        # Only two values leave this step, and both are checked first. The
        # reason is for people and stays in the log.
        action, tag = decision["action"], decision["tag"]
        if action not in ("publish", "none", "skip") or (tag and not STABLE_TAG.match(tag)):
            print("release check failed: refusing to write an unexpected decision", file=sys.stderr)
            return 1
        with open(args.github_output, "a", encoding="utf-8") as handle:
            handle.write(f"action={action}\ntag={tag}\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
