# Questions and answers

**Why is `.gitignore` not enough?**
A `.gitignore` entry does nothing for a file that was committed before the entry existed, or that somebody added by force. `llm-lint` scans every file that git tracks, also when an ignore entry matches it. Untracked files that `.gitignore` covers are skipped.

**How do I stop Claude Code from adding `Co-authored-by` and its footer?**
Edit `~/.claude/settings.json`:

```json
{ "attribution": { "commit": "", "pr": "", "sessionUrl": false } }
```

`commit` and `pr` remove the trailer and the pull request line. `sessionUrl` removes the `Claude-Session:` link that cloud and Remote Control sessions add. Older versions use `"includeCoAuthoredBy": false` instead, which is now deprecated. A tool that writes to GitHub for you can add its own footer, which these settings may not cover.

**Does it slow down CI?**
On 28 December 2026, version 0.6.0 scanned 10,000 small source files in about 0.1 seconds. That was a Linux PC with 16 threads, a history of one commit and the files already in memory, so expect more on a small CI machine. One pass over each file finds the lines that could match, and only those reach the regular expressions. Files and git history are scanned side by side, and a scan starts no other program. To measure your own checkout, run this in a clone of this repository:

```bash
LLMLINT_BENCH_REPO=/path/to/repo go test ./internal/engine -run xxx -bench ScanRepo
```

**Does it work on shallow clones?**
Yes, but the commit rules need history. With `actions/checkout`, use `fetch-depth: 0`. On a shallow clone, `llm-lint` still runs the path and text rules and prints a note that it saw only part of the history.

**My repository mentions `CLAUDE.md` in its documentation or tests. How do I avoid false findings?**
Rules for file names only look at names, so a mention in a text is fine. If a rule does report something you want to keep, add the path to the `ignore` list in [`.llmlint.yaml`](configuration.md), or turn the rule off. `LLM013` and `LLM014` are the usual ones for repositories that contain such text on purpose.

**Why is the npm package named `@jadenrazo/llm-lint`?**
The plain name `llm-lint` on npm belongs to an unrelated project.
