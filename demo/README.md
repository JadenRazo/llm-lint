# demo/ - the README demo

The animation at the top of the README shows one example, start to finish: a
developer runs `llm-lint scan` and gets an `LLM001` finding for a `CLAUDE.md`
that Git still tracks even though `.gitignore` lists it; a CI job running the
same check fails; `--fix-preview` shows the change; `--fix` untracks the file
and keeps it on disk; and after the developer commits, the same CI job passes.

Every command, output line, exit code and version in it comes from running a
real release binary. Captions and layout are editorial and are drawn outside
the panel. The CI scenes run the CLI's GitHub reporter locally against a fresh
checkout; they are not a recording of a GitHub Actions run.

## Source of truth

| What | Where |
| --- | --- |
| Which release is shown, download and verification | [`release.py`](release.py) |
| The example repository, the five commands, every check | [`capture.py`](capture.py) |
| Layout, colours, timing, captions | [`render.py`](render.py) |
| One entry point for local and automated builds | [`build.py`](build.py) |
| Validation and the push to `demo-media` | [`publish.py`](publish.py) |
| Fixture and renderer versions | [`versions.py`](versions.py) |
| Pinned fonts and Python packages | [`fonts/`](fonts), [`requirements.txt`](requirements.txt) |
| Automation | [`demo-media.yml`](../.github/workflows/demo-media.yml) |

The example repository is created in a temporary directory with its own Git
configuration, a fixed identity and dates, no remotes and no hooks, and a
policy with `fix.git_history: none`. `--fix` runs there once and nowhere else.
The build stops, and writes nothing, on an unexpected finding, a missing
annotation, an error or stale-baseline exit, a version that does not match, or
output it cannot draw in full.

## Two copies

| Copy | Location | Shows the version | Updated by |
| --- | --- | --- | --- |
| Release media | `demo/` on the `demo-media` branch | yes, once | `demo-media.yml`, after each stable release |
| Evergreen snapshot | `demo/demo.gif`, `demo/demo.mp4` on `main` | no | a reviewed pull request, using `record.sh` |

The README on `main` shows the release media. Its image points at
`https://raw.githubusercontent.com/JadenRazo/llm-lint/demo-media/demo/demo.gif`,
so a new stable release changes what the README shows without a commit to
`main`. The switch was made after the first publish, for v0.5.0, was verified.

The evergreen snapshot was built from a real release, but it names no version
so that it does not go stale. Nothing updates it automatically. It is the
fallback, and it keeps the original link to `demo/demo.gif` working for pages
that already embed it.

## Regenerate locally

```sh
python3 -m pip install --require-hashes --no-deps -r demo/requirements.txt
bash demo/record.sh
```

`record.sh` downloads the latest stable release for this machine, checks the
archive against `checksums.txt`, verifies the cosign signature, runs the
example and replaces `demo/demo.gif` and `demo/demo.mp4`. The transcript, one
still per scene and a manifest land in `demo/out/`, which Git ignores. It needs
`git`, Python 3.12 with the pinned packages, and
[`cosign`](https://docs.sigstore.dev/cosign/system_config/installation/).
Linux and macOS are supported.

Other builds go through `build.py` directly:

```sh
python3 demo/build.py --tag v0.5.0 --variant release --out /tmp/demo    # what the workflow builds
python3 demo/build.py --binary ./bin/llm-lint --out /tmp/demo           # a local build, preview only
python3 demo/build.py --latest --skip-signature --out /tmp/demo         # no cosign, preview only
```

Media built from a local binary or without the signature check records that
in its manifest, and `publish.py` refuses it.

After changing the example or the drawing, bump `FIXTURE_VERSION` or
`RENDERER_VERSION` in `versions.py`. That is what tells the workflow to publish
new media for a release it already shows.

## Tests and a dry run

```sh
python3 -m unittest discover -s demo/tests
```

The tests use a simulated CLI, release metadata recorded from v0.5.0 and a
local bare repository as the remote. They need no network. One test runs a real
binary when you point it at one:

```sh
LLM_LINT_DEMO_BINARY=/path/to/llm-lint python3 -m unittest discover -s demo/tests -k RealBinary
```

For a full run that publishes nowhere, build the release media and push it to
a scratch repository:

```sh
git init --bare /tmp/demo-remote.git
python3 demo/build.py --latest --variant release --out /tmp/demo
mkdir /tmp/demo-incoming
cp /tmp/demo/demo.gif /tmp/demo/demo.mp4 /tmp/demo/manifest.json /tmp/demo-incoming/
python3 demo/publish.py publish /tmp/demo-incoming --tag v0.5.0 --remote /tmp/demo-remote.git
```

Running the last command twice makes one commit, not two. On GitHub, run the
workflow with `dry_run` to resolve, verify and render without publishing; the
media, transcript and stills are attached to the run as artifacts.

## How the automatic update works

`demo-media.yml` runs when the `release` workflow completes, once a day, and on
manual dispatch. Each run:

1. **Resolves** the latest stable GitHub release. Drafts, prereleases, releases
   with missing assets and releases npm does not serve yet are skipped, and the
   published demo is left alone. If the `demo-media` manifest already names the
   same release, archive digest, fixture and renderer versions, nothing happens.
2. **Renders** with read-only permissions, in two steps. The first has the
   read-only API token and runs no release code: it downloads the tagged
   archive and verifies it. The second has no token: it requires
   `llm-lint version --short` and the binary's commit to match the tag, runs
   the example and builds the media.
3. **Publishes** in a separate job, the only one with `contents: write`. It
   accepts exactly `demo.gif`, `demo.mp4` and `manifest.json`, checks them by
   size, leading bytes and hash, asks GitHub again for the latest release, and
   pushes one commit to `demo-media` without force. It never checks the branch
   out, so the commit holds those three files and a README and nothing else.
   It then waits until the public URLs serve the manifest it just pushed.

Publishing is off until the repository variable `DEMO_MEDIA_PUBLISH` is set to
`true` (`gh variable set DEMO_MEDIA_PUBLISH --body true`). Without it every run
stops after rendering, and the run summary says so. Setting it to anything
else turns publishing off again without touching the workflow.

The workflow never writes to `main`, never changes a release, and does not run
on pull requests. Its failure does not fail or block a release.

Limits worth knowing:

- A release that npm does not serve as `latest` is skipped, not failed. A
  skipped run is green with the reason in its summary; `release-health.yml` is
  what raises that problem.
- Media drawn by a higher `FIXTURE_VERSION` or `RENDERER_VERSION` is never
  replaced by a run of older code, so re-running an old workflow run, or only
  its publish job, cannot undo a newer drawing. The other side of that rule:
  never lower one of those versions, and do not revert a bump. While `main`
  carries a lower version than the published media, every run skips with
  "built by newer demo tooling" and stays green. To undo a drawing change,
  change the code back and bump the version again.
- GitHub disables a workflow that has a schedule after 60 days without
  repository activity, and that stops all of its triggers. Re-enable it with
  `gh workflow enable demo-media.yml`.
- `raw.githubusercontent.com` caches for about five minutes, so a page that
  embeds the `demo-media` URL can show the previous media briefly after an
  update.

## Retry

A run that fails before the push leaves the published demo unchanged. If only
the last step fails ("Verify the public URLs"), the branch already holds the
new media and the public URLs could not be confirmed in time; check with
`python3 demo/publish.py verify-live` before doing anything else. Otherwise fix
the cause, then:

```sh
gh workflow run demo-media.yml               # resolve, render and publish again
gh workflow run demo-media.yml -f dry_run=true
```

Re-running does not touch the release, the tag or npm.

## Roll back

The `demo-media` branch keeps every published version as a commit.

1. Stop the automation, or the next run will publish again:
   `gh variable set DEMO_MEDIA_PUBLISH --body false`
2. Revert the bad commit on `demo-media` and push it as a normal commit:
   `git revert <commit>`. Do not force-push.
3. Fix the cause on `main`. If the drawing or the example was wrong, bump the
   version in `versions.py`; do not lower it.
4. `gh variable set DEMO_MEDIA_PUBLISH --body true`, then run the workflow.

If the latest release itself was withdrawn and an older one is latest again,
run the workflow with `allow_downgrade`; without it the workflow will not
replace a demo that shows a newer release.

Taking the automated media out of the README is one edit: point the image back
at `demo/demo.gif`, the evergreen snapshot.

## Verify the displayed version

```sh
curl -sSf https://raw.githubusercontent.com/JadenRazo/llm-lint/demo-media/demo/manifest.json
python3 demo/publish.py verify-live
```

The manifest names the release tag, its commit, the archive and binary
digests, the fixture and renderer versions and the sha256 of each media file.
`verify-live` downloads the published files and checks them against it. The
tag in the manifest should equal the version drawn in the top right of the
animation and the latest release on the releases page.

## `seed-demo-pr.sh` - a pull request with failing checks

For screenshots of the CI gate on a real pull request (Checks tab, Code
Scanning tab, inline annotations).

```sh
bash demo/seed-demo-pr.sh
```

Creates a local-only branch `demo/llm-lint-violations` with intentional
violations and prints the `git push` and `gh pr create` commands to run when you
are ready. The script never pushes on its own. Afterwards:

```sh
gh pr close --delete-branch <PR-number>
git checkout main
git branch -D demo/llm-lint-violations
```
