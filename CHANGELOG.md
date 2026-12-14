# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed

- The README demo is now built from a real release binary in a disposable
  example repository, and shows one check running locally and in CI. A
  separate `demo-media` workflow rebuilds it after each stable release and
  publishes it to the `demo-media` branch, which is where the README image now
  comes from. The CLI is unchanged.

## [0.5.0] - 2026-12-12

### Added

- Rule `LLM016` (error): `Claude-Session: https://claude.ai/...` commit
  trailers, which Claude Code cloud and Remote Control sessions add separately
  from the co-author trailer. `--fix` can remove them.
- Reusable workflow `.github/workflows/scan.yml`, so other repositories can run
  a pinned scan with one `uses:` line.

### Fixed

- Files that git tracks are now scanned even when `.gitignore` matches them.
  They used to be skipped, so a `CLAUDE.md` committed before its ignore entry
  was added passed the scan. Untracked ignored files are still skipped.
- The commit limit now counts newest commits first across all parents. On a
  merge commit, including the one CI checks out for a pull request, it could be
  spent on old base history, so incoming commits passed unread in repositories
  with more than 1000 commits.
- `--since <ref>` now scans exactly the commits not reachable from `<ref>`, like
  `git log <ref>..HEAD`. After merging the base branch it could stop early or
  walk unrelated history.
- Shallow clones: the commits that are present are now scanned. The scan used to
  give up with `object not found` at the edge of the clone. `--fix` leaves the
  oldest available commit alone, because rewriting it would drop its history.
- `scan.git_history_depth: 0` now scans full history as documented; it was
  silently replaced with the default of 1000. Negative values are rejected.

### Security

- Build with Go 1.26.12 and `golang.org/x/net` v0.64.0, which fix three
  vulnerabilities `govulncheck` reports as reachable: GO-2026-7049,
  GO-2026-7051 and GO-2026-7052 (`net/http`).

The fixes and the new rule can surface findings in repositories that passed on
0.4.x. Use `llm-lint baseline create` to accept existing ones. With more than
1000 commits, the default limit now selects a different set, so entries in an
existing baseline can be reported as stale; set `git_history_depth: 0` before
pruning it.

## [0.4.1] - 2026-08-16

> v0.4.0 was released on GitHub but never reached npm: the publish failed on an
> expired registry token, and the registry answers an unauthorised publish to an
> existing scoped package with a bare 404, so it read as "package not found".
> v0.4.1 is that release plus the two fixes below, both of which v0.4.0 would
> have shipped. **v0.4.0 is not on npm and will not be** - install 0.4.1.

### Security

- Build with Go 1.26.6, which fixes four standard-library vulnerabilities that
  `govulncheck` reports as reachable from this code: GO-2026-6218 (`net/url`),
  GO-2026-6090 (`crypto/tls`), GO-2026-5972 (`encoding/asn1`) and GO-2026-5026
  (`net/http`). The v0.4.0 binaries were built with Go 1.26.5 and carry all
  four.

### Fixed

- **The published package no longer requires Node 24.** A dependency bot rewrote
  `engines.node` in the npm package from `>=18.20.8` to `>=24.15.0`, treating a
  consumer support floor as a build toolchain pin. Shipping that would have broken
  `npx @jadenrazo/llm-lint` for every user on Node 18, 20 or 22 LTS. Restored to
  `>=18.20.8`, and the platform packages now inherit the same value instead of
  declaring their own.

### Added

- `publish-npm.yml`: replays only the npm publish for an existing release, from
  the archives attached to it, with every archive checksum-verified against the
  release's own `checksums.txt`. A failed npm step no longer requires moving a
  tag or re-running goreleaser.
- `release-health.yml`: weekly check that npm serves the version GitHub
  advertises, that the publish credential is still live, and that the current
  `latest` really installs and runs. Keeps one issue current instead of filing a
  new one each week.
- The release job now verifies its npm credential before anything irreversible
  happens, and installs the published package from the public registry
  afterwards to confirm it actually works.
- CI now exercises the npm packaging on every pull request
  (`check-manifests.mjs`, `smoke-build.mjs`), which is what catches the
  `engines.node` class of regression above.

## [0.4.0] - 2026-08-07

### Added

- SARIF output now includes stable `partialFingerprints` (`llmLint/v1`, the
  same sha256 identity the baseline uses), per-rule
  `properties.security-severity` (error 8.0 / warning 5.0 / info 3.0),
  per-rule `helpUri`, and `runAutomationDetails.id` (`llm-lint/scan`) so
  GitHub code scanning tracks findings across runs and buckets them by
  severity.
- `--version` flag on the root command; `llm-lint version` now prints
  `llm-lint <version> (commit <sha>, built <date>, <go version>)`, with
  `version --short` keeping the old bare-version output for scripts.
  Release builds inject `commit` and `date` via ldflags (Makefile and
  goreleaser).
- JSON report's `scanned` block gains `files_walked` and `bytes_read`, so a
  scan's cost (files visited, content read) is visible, not just what it kept.
- `baseline create/update/status/prune` show the live progress line and
  accept `--no-progress`; they also honor Ctrl-C cancellation.
- Distinct exit code `3` for stale-baseline failures (was overloaded onto `1`).
- CI: test matrix across ubuntu / windows / macos (`go test -race` everywhere,
  coverage gate on ubuntu), a `gofmt -l` check in the lint job, and extra
  golangci-lint linters (errorlint, noctx) plus gofmt/goimports formatters.

### Changed

- Shared helpers consolidated into `internal/textutil` (ShortSHA, Indent,
  IsTTY) and `internal/testutil` (Itoa, CompareGolden, InitRepo); `scan` and
  the `baseline` subcommands now share one flag-registration and
  engine-construction path (`cmd/llm-lint/scan_options.go`).

### Fixed

- Config loading no longer fails silently: strict YAML (unknown keys are
  errors), and rule IDs, categories, severities, `fail_on`, and ignore globs
  are validated at load time instead of quietly disabling rules or dropping
  findings.
- `--include`/`--exclude` rule IDs and `--fail-on` values are validated
  before scanning.
- Ignore matching uses slash-normalized `doublestar.Match`, fixing glob
  behavior on Windows.
- Command logic no longer calls `os.Exit` directly; exit codes flow through
  a typed error so deferred cleanup runs and paths are testable.

### Performance

- Content-rule regexes compile once per scan instead of per line; fixer
  pattern caches are package-level.
- `--fix-git-history scanned` loads commit metadata in a single `git log`
  pass instead of two subprocesses per commit.
- Ignored directories (e.g. `vendor/**`) are pruned from the walk instead of
  being filtered file-by-file after walking the whole subtree.
- Ctrl-C cancels in-flight walkers, git iteration, and git subprocesses via
  context propagation.

### Security

- Bumped `go-git` to v5.19.2, `golang.org/x/crypto` to v0.54.0, and
  `golang.org/x/net` to v0.57.0, clearing all 17 open Dependabot alerts
  (including 7 critical); `govulncheck` reports 0 reachable vulnerabilities.
- Dependency and CI-action refresh via Renovate (checkout v6, setup-go v6,
  setup-node v6, upload-artifact v7, codeql-action v4, docker actions v4,
  golangci-lint-action v9, goreleaser-action v7, cosign-installer v4,
  Node.js 24, go-sarif); workflows run with explicit least-privilege
  permissions and timeouts.
- **Release signing now emits a Sigstore bundle.** Releases ship
  `checksums.txt.bundle` (signature + certificate in one file) instead of the
  separate `checksums.txt.sig` and `checksums.txt.pem`. cosign v3 — pulled in
  by the `cosign-installer` v4 bump above — removed `--output-signature` and
  `--output-certificate`, leaving `--bundle` as the only way to emit
  verification material. Verify with
  `cosign verify-blob --bundle checksums.txt.bundle ... checksums.txt`; see
  [SECURITY.md](./SECURITY.md), which also documents verifying pre-v0.4.0
  releases that still use the two-file form.
