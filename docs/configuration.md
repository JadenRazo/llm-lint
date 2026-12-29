# Configuration, baseline and fixes

## Configuration file

Put a `.llmlint.yaml` at the root of your repository. Every key is optional. An unknown key, rule ID or severity is an error, so a typing mistake cannot switch a rule off without a sign.

```yaml
version: 1

# Filter to specific categories. Omit for "all".
categories:
  - claude
  - cursor
  - copilot

# Per-rule overrides
rules:
  LLM013:
    severity: warning   # bump info to warning
  LLM004:
    enabled: false      # allow the Claude footer in commit messages

# Paths to ignore (gitignore-style globs). Your list replaces the default one,
# which covers vendor, node_modules and minified files.
ignore:
  - "vendor/**"
  - "node_modules/**"
  - "**/*.min.js"
  - "testdata/**"

# Scan modes
scan:
  filesystem: true
  git_history: true
  git_history_depth: 1000   # 0 = full history
  pull_request: true        # title and description, in GitHub Actions

# Auto-fix policy used when `llm-lint scan --fix` runs
fix:
  git_history: latest        # none | latest | scanned

fail_on: error              # error | warning | info | none
```

A more annotated example lives in [`examples/.llmlint.yaml`](../examples/.llmlint.yaml).

## Baseline

A repository with old findings would fail CI on the first day. The baseline file accepts the current findings. They are still reported and marked `(baselined)`, but they no longer fail the scan.

```bash
llm-lint baseline create        # snapshots .llmlint-baseline.yaml from current findings
git add .llmlint-baseline.yaml  # commit it; the file is meant to be in version control
```

After this, `llm-lint scan` does not fail on them, but still fails on anything new. As the team fixes baselined findings:

```bash
llm-lint baseline status        # see how many are baselined / new / stale
llm-lint baseline prune         # drop entries that no longer match any finding
llm-lint baseline update        # re-snapshot (alias for `create --force`)
```

The goal is to shrink the baseline toward zero. Stale entries (an entry whose finding has been fixed) print a warning by default; set `baseline.stale_action: fail` in `.llmlint.yaml` to enforce cleanup in CI.

Fingerprints are stable across line shifts (for content findings) and severity changes (severity is config, not finding identity). Path renames invalidate path findings, on purpose: a rename is a deliberate change. SARIF output emits `baselineState: unchanged` for baselined findings, so GitHub code scanning does not show them as new in a pull request.

## Auto-fix

For deterministic cleanup, run:

```bash
llm-lint scan --fix
```

Auto-fix removes matching boilerplate/comment-marker lines, appends safe ignore patterns to `.gitignore`, untracks local AI/tool files with `git rm --cached` while keeping them in your working tree, and can remove configured trailers or markers from the latest commit message. It removes a line only if the line starts with the marker, apart from comment signs and markup. Code or text that mentions one stays, and so does the subject of a commit. Those findings are left for you to fix.

Preview the same plan without changing files, the git index, or history:

```bash
llm-lint scan --fix-preview
```

Commit-message cleanup is configurable:

```bash
llm-lint scan --fix-preview --fix-git-history scanned # preview broad history cleanup
llm-lint scan --fix --fix-git-history latest   # default: only HEAD
llm-lint scan --fix --fix-git-history scanned  # rewrite all matching scanned commits on HEAD history
llm-lint scan --fix --fix-git-history none     # leave commit findings as manual
```

Use `scanned` only when repository policy permits rewriting every matching finding in the scanned history. This changes commit IDs for cleaned commits and their descendants, and rewritten commits will not retain commit signatures. Preview first, preserve required attribution, and coordinate before using it on shared branches.

## Commands

```
llm-lint scan [path]              # scan dir (default ".")
llm-lint scan --format sarif --output llm-lint.sarif
llm-lint scan --fail-on warning
llm-lint scan --no-git            # skip history scan
llm-lint scan --since v1.0.0      # only commits not reachable from this ref
llm-lint scan --staged-only       # scan the git index (pre-commit hook mode)
llm-lint scan --fix-preview       # preview autofix changes without writing
llm-lint scan --fix --fix-git-history scanned
llm-lint scan --include LLM015 --exclude LLM004
llm-lint rules                    # list all rules with severity + category
llm-lint rules show LLM003        # full description + remediation
llm-lint hook install             # add a pre-commit hook, finds the right kind itself
llm-lint hook status              # show current hook installation state
llm-lint hook uninstall           # remove the managed hook
llm-lint baseline create          # snapshot current findings into .llmlint-baseline.yaml
llm-lint baseline status          # show matched / new / stale counts
llm-lint baseline prune           # drop stale baseline entries
llm-lint version
```

`llm-lint scan --help` lists every option.
