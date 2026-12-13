#!/usr/bin/env python3
"""Build the README demo media from a real llm-lint binary.

One path for local and automated builds:

    python3 demo/build.py --latest --out demo/out          # latest stable release
    python3 demo/build.py --tag v0.5.0 --out demo/out      # one tagged release
    python3 demo/build.py --binary ./bin/llm-lint --out /tmp/demo   # a local build

The workflow splits the first form in two, so that no token is in the
environment while the binary runs:

    python3 demo/release.py fetch --tag v0.5.0 --out /tmp/rel   # has the API token
    python3 demo/build.py --verified /tmp/rel --out demo/out    # has none

release.py downloads and verifies the release, capture.py runs the binary in a
disposable example repository and checks every result, and render.py draws the
verified sequence. A failed check writes nothing to --out, so the last good
media stays in place.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import shutil
import sys
import tempfile
from pathlib import Path

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))

import capture  # noqa: E402
import release  # noqa: E402
import render  # noqa: E402

MEDIA = ("demo.gif", "demo.mp4")


def sha256(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def obtain_binary(args: argparse.Namespace, work: Path) -> dict[str, str]:
    """Return the binary to demonstrate and where it came from."""
    if args.binary:
        return {"binary": args.binary, "tag": "", "version": args.expect_version or "", "commit": "",
                "archive": "", "archive_sha256": "", "signature": "not verified (local binary)"}
    if args.verified:
        source = release.load_verified(Path(args.verified))
    else:
        work.mkdir(parents=True)
        source = release.fetch_verified(args.repo, work, tag=args.tag, cosign=args.cosign,
                                        skip_signature=args.skip_signature)
    if args.expect_version and args.expect_version != source["version"]:
        raise release.ReleaseError(f"{source['tag']} is not version {args.expect_version}")
    return source


def build(args: argparse.Namespace) -> dict:
    out = Path(args.out)
    out.mkdir(parents=True, exist_ok=True)
    # Staged next to the destination and moved only after every check passed.
    stage = Path(tempfile.mkdtemp(prefix=".demo-build-", dir=out))
    try:
        source = obtain_binary(args, stage / "release")
        data = capture.capture(Path(source["binary"]), source["version"] or None)
        tool = data["tool"]
        if source["commit"] and tool["commit"] != source["commit"]:
            raise capture.CaptureError(
                f"the binary was built from {tool['commit'] or 'an unknown commit'}, "
                f"but {source['tag']} points at {source['commit']}"
            )
        show_version = args.variant == "release"
        if show_version and not tool["stable"]:
            raise capture.CaptureError(
                f"release media needs a stable release binary; this one reports {tool['version']!r}"
            )
        frames, stills = render.build_frames(data, show_version=show_version)

        built = stage / "built"
        (built / "stills").mkdir(parents=True)
        gif, mp4 = built / "demo.gif", built / "demo.mp4"
        render.write_gif(frames, gif)
        gif_facts = render.check_gif(gif, frames)
        render.write_mp4(frames, mp4, render.find_ffmpeg(args.ffmpeg))
        for number, still in enumerate(stills, 1):
            still.save(built / "stills" / f"scene-{number}.png")
        (built / "transcript.txt").write_text(capture.transcript(data), encoding="utf-8")
        manifest = {
            "schema": 1,
            "variant": args.variant,
            "source": {
                "tag": source["tag"],
                "version": tool["version"],
                "commit": tool["commit"],
                "archive": source["archive"],
                "archive_sha256": source["archive_sha256"],
                "binary_sha256": tool["binary_sha256"],
                "signature": source["signature"],
            },
            "fixture_version": capture.FIXTURE_VERSION,
            "renderer_version": render.RENDERER_VERSION,
            "media": {
                "demo.gif": {"sha256": sha256(gif), **gif_facts},
                "demo.mp4": {"sha256": sha256(mp4), "bytes": mp4.stat().st_size},
            },
        }
        (built / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
        if (out / "stills").exists():
            shutil.rmtree(out / "stills")
        for item in sorted(built.iterdir()):
            os.replace(item, out / item.name)
        if args.install:
            for name in MEDIA:
                shutil.copyfile(out / name, Path(args.install) / name)
    finally:
        shutil.rmtree(stage, ignore_errors=True)
    manifest["checks"] = data["checks"]
    return manifest


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    origin = parser.add_mutually_exclusive_group(required=True)
    origin.add_argument("--latest", action="store_true", help="download and verify the latest stable release")
    origin.add_argument("--tag", help="download and verify this release tag, e.g. v0.5.0")
    origin.add_argument("--verified", metavar="DIR",
                        help="use a release already downloaded by 'release.py fetch --out DIR'")
    origin.add_argument("--binary", help="use a local binary; the result cannot be published")
    parser.add_argument("--out", required=True,
                        help="directory for demo.gif, demo.mp4, manifest.json, transcript.txt and stills/")
    parser.add_argument("--variant", choices=("release", "evergreen"), default="evergreen",
                        help="release shows the binary's version once; evergreen omits it (default)")
    parser.add_argument("--install", help="also copy demo.gif and demo.mp4 into this directory")
    parser.add_argument("--repo", default=os.environ.get("GITHUB_REPOSITORY") or release.DEFAULT_REPO)
    parser.add_argument("--expect-version", help="fail unless the binary reports exactly this version")
    parser.add_argument("--cosign", help="cosign executable (default: from PATH)")
    parser.add_argument("--skip-signature", action="store_true",
                        help="local preview only: skip cosign; the manifest records it and cannot be published")
    parser.add_argument("--ffmpeg", help="ffmpeg executable (default: the pinned imageio-ffmpeg, then PATH)")
    args = parser.parse_args(argv)
    try:
        manifest = build(args)
    except (release.ReleaseError, capture.CaptureError, render.RenderError) as err:
        print(release.log_safe(f"demo build failed, nothing was written: {err}"), file=sys.stderr)
        return 1
    for check in manifest.pop("checks"):
        print(f"ok  {check['name']}: {check['detail']}")
    source = manifest["source"]
    gif = manifest["media"]["demo.gif"]
    print(f"source    {source['tag'] or 'local binary'}, llm-lint {source['version']}, "
          f"signature {source['signature']}")
    print(f"demo.gif  {gif['bytes']} bytes, {gif['frames']} frames, {gif['duration_ms']} ms, loops forever")
    print(f"demo.mp4  {manifest['media']['demo.mp4']['bytes']} bytes")
    print(f"wrote {args.variant} media to {args.out}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
