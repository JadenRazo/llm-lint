package gitscan_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/JadenRazo/llm-lint/internal/gitscan"
	"github.com/JadenRazo/llm-lint/internal/rules"

	_ "github.com/JadenRazo/llm-lint/internal/rules/builtin"
	"github.com/JadenRazo/llm-lint/internal/testutil"
)

type testCfg struct {
	disabled map[string]bool
	since    string
	depth    int
}

func (c *testCfg) IsRuleEnabled(id string) bool                                  { return !c.disabled[id] }
func (c *testCfg) EffectiveSeverity(_ string, def rules.Severity) rules.Severity { return def }
func (c *testCfg) HistoryDepth() int                                             { return c.depth }
func (c *testCfg) Since() string                                                 { return c.since }

func makeRepo(t *testing.T, commits []commit) string {
	t.Helper()
	dir := t.TempDir()
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range commits {
		fname := filepath.Join(dir, "f"+testutil.Itoa(i)+".txt")
		if err := os.WriteFile(fname, []byte(c.fileContent), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := wt.Add(filepath.Base(fname)); err != nil {
			t.Fatal(err)
		}
		_, err := wt.Commit(c.msg, &git.CommitOptions{
			Author: &object.Signature{
				Name:  c.author,
				Email: c.email,
				When:  time.Date(2026, 5, 1, 12, i, 0, 0, time.UTC),
			},
			AllowEmptyCommits: false,
		})
		if err != nil {
			t.Fatalf("commit %d: %v", i, err)
		}
	}
	return dir
}

type commit struct {
	msg         string
	fileContent string
	author      string
	email       string
}

func TestGitScan_DetectsClaudeTrailer(t *testing.T) {
	root := makeRepo(t, []commit{
		{
			msg:         "feat: clean commit\n\nNothing here.\n",
			fileContent: "x", author: "Alice", email: "alice@corp.example",
		},
		{
			msg:         "feat: dirty commit\n\nLooks nice.\n\nCo-authored-by: Claude <noreply@anthropic.com>\n",
			fileContent: "y", author: "Bob", email: "bob@corp.example",
		},
	})

	cfg := &testCfg{depth: 100}
	s := mustNewScanner(t, cfg)
	res, err := s.Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if res.CommitsScanned != 2 {
		t.Errorf("commits scanned: got %d want 2", res.CommitsScanned)
	}
	hits := 0
	for _, m := range res.Matches {
		if m.Rule.ID == "LLM003" {
			hits++
			if !contains(m.Snippet, "Claude") {
				t.Errorf("expected snippet to mention Claude, got %q", m.Snippet)
			}
		}
	}
	if hits != 1 {
		t.Errorf("expected 1 LLM003 hit; got %d", hits)
	}
}

func TestGitScan_HumanNamedClaude_NotFlagged(t *testing.T) {
	// A real contributor named Claude with a personal (non-Anthropic) email
	// must not trigger LLM003. Locks in the regex tightening that removed
	// the over-broad `claude\s*<` pattern.
	root := makeRepo(t, []commit{
		{
			msg:         "feat: thing\n\nCo-authored-by: Claude Dupont <claude@example.com>\n",
			fileContent: "h", author: "Alice", email: "alice@corp.example",
		},
	})
	cfg := &testCfg{depth: 100}
	s := mustNewScanner(t, cfg)
	res, err := s.Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range res.Matches {
		if m.Rule.ID == "LLM003" {
			t.Errorf("LLM003 must not flag a real contributor named Claude with a non-Anthropic email; snippet=%q", m.Snippet)
		}
	}
}

func TestGitScan_ClaudeSessionTrailer(t *testing.T) {
	cases := []struct {
		name string
		msg  string
		want bool
	}{
		{"session trailer", "feat: thing\n\nBody.\n\nClaude-Session: https://claude.ai/code/session_01ABC\n", true},
		{"alongside other trailers", "feat: thing\n\nSigned-off-by: Eve <eve@example.com>\nclaude-session: https://claude.ai/code/session_01ABC\n", true},
		{"hand-written line without the URL", "docs: notes\n\nClaude-Session: planning notes from Tuesday\n", false},
		{"URL discussed in prose", "docs: explain\n\nThe bot adds Claude-Session: https://claude.ai/code/x to commits.\n\nSigned-off-by: Eve <eve@example.com>\n", false},
		{"prose that continues after the URL", "docs: explain\n\nClaude-Session: https://claude.ai/code/ID which links back to the run.\n", false},
		{"other session trailer", "feat: thing\n\nDebug-Session: https://example.com/claude.ai/1\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := makeRepo(t, []commit{{msg: tc.msg, fileContent: "s", author: "Alice", email: "alice@corp.example"}})
			res, err := mustNewScanner(t, &testCfg{depth: 100}).Scan(root)
			if err != nil {
				t.Fatal(err)
			}
			got := false
			for _, m := range res.Matches {
				if m.Rule.ID == "LLM016" {
					got = true
				}
			}
			if got != tc.want {
				t.Errorf("LLM016 fired = %v, want %v for message:\n%s", got, tc.want, tc.msg)
			}
		})
	}
}

func TestGitScan_DetectsClaudeMessageFooter(t *testing.T) {
	root := makeRepo(t, []commit{
		{
			msg:         "feat: thing\n\n🤖 Generated with [Claude Code](https://claude.com/code)\n\nCo-Authored-By: Claude <noreply@anthropic.com>\n",
			fileContent: "z", author: "Carol", email: "carol@corp.example",
		},
	})
	cfg := &testCfg{depth: 100}
	s := mustNewScanner(t, cfg)
	res, err := s.Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, m := range res.Matches {
		got[m.Rule.ID]++
	}
	if got["LLM003"] == 0 {
		t.Errorf("expected LLM003; matches=%v", got)
	}
	if got["LLM004"] == 0 {
		t.Errorf("expected LLM004 (message rule); matches=%v", got)
	}
}

func TestGitScan_DetectsCopilotTrailer(t *testing.T) {
	root := makeRepo(t, []commit{
		{
			msg:         "feat: do thing\n\nCo-authored-by: GitHub Copilot <copilot@github.com>\n",
			fileContent: "p", author: "Dan", email: "dan@corp.example",
		},
	})
	cfg := &testCfg{depth: 100}
	s := mustNewScanner(t, cfg)
	res, err := s.Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	hit := false
	for _, m := range res.Matches {
		if m.Rule.ID == "LLM012" {
			hit = true
		}
	}
	if !hit {
		t.Errorf("expected LLM012 (Copilot trailer)")
	}
}

func TestGitScan_CleanRepo_NoFindings(t *testing.T) {
	root := makeRepo(t, []commit{
		{msg: "feat: clean\n", fileContent: "a", author: "Eve", email: "eve@corp.example"},
		{msg: "fix: also clean\n\nSigned-off-by: Eve <eve@corp.example>\n", fileContent: "b", author: "Eve", email: "eve@corp.example"},
	})
	cfg := &testCfg{depth: 100}
	s := mustNewScanner(t, cfg)
	res, err := s.Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Matches) != 0 {
		t.Errorf("expected no findings; got %v", res.Matches)
	}
}

func TestGitScan_NotARepo_ReturnsErr(t *testing.T) {
	dir := t.TempDir()
	cfg := &testCfg{depth: 100}
	s := mustNewScanner(t, cfg)
	_, err := s.Scan(dir)
	if err == nil {
		t.Errorf("expected error scanning non-git dir")
	}
}

func TestGitScan_DepthZeroScansFullHistory(t *testing.T) {
	var commits []commit
	for i := 0; i < 5; i++ {
		commits = append(commits, commit{msg: "c\n", fileContent: string(rune('a' + i)), author: "Eve", email: "eve@corp.example"})
	}
	res, err := mustNewScanner(t, &testCfg{depth: 0}).Scan(makeRepo(t, commits))
	if err != nil {
		t.Fatal(err)
	}
	if res.CommitsScanned != len(commits) {
		t.Errorf("depth=0 should scan all %d commits; got %d", len(commits), res.CommitsScanned)
	}
}

const sessionTrailer = "feat: incoming\n\nClaude-Session: https://claude.ai/code/session_01ABC\n"

// graphRepo builds commit graphs with explicit parents and committer times.
func graphRepo(t *testing.T) (root string, commitAt func(minute int, msg string, parents ...plumbing.Hash) plumbing.Hash) {
	t.Helper()
	root = testutil.InitRepo(t)
	repo, err := git.PlainOpen(root)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return root, func(minute int, msg string, parents ...plumbing.Hash) plumbing.Hash {
		t.Helper()
		sig := &object.Signature{Name: "Eve", Email: "eve@corp.example", When: start.Add(time.Duration(minute) * time.Minute)}
		h, err := wt.Commit(msg, &git.CommitOptions{Author: sig, Committer: sig, Parents: parents, AllowEmptyCommits: true})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
}

func assertOnlyTrailerCommit(t *testing.T, root string, cfg *testCfg, want plumbing.Hash, wantScanned int) {
	t.Helper()
	res, err := mustNewScanner(t, cfg).Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if res.CommitsScanned != wantScanned {
		t.Errorf("scanned %d commits, want %d", res.CommitsScanned, wantScanned)
	}
	var got []string
	for _, m := range res.Matches {
		if m.Rule.ID == "LLM016" {
			got = append(got, m.CommitSHA)
		}
	}
	if len(got) != 1 || got[0] != want.String() {
		t.Errorf("LLM016 commits = %v, want [%s]", got, want)
	}
}

// CI checks out a pull request as a merge commit: first parent = base branch,
// second parent = the incoming commits. A base longer than the depth limit must
// not hide them.
func TestGitScan_DepthLimitStillReachesMergedBranch(t *testing.T) {
	root, commitAt := graphRepo(t)
	fork := commitAt(0, "chore: root\n")
	base := fork
	for i := 1; i <= 20; i++ {
		base = commitAt(i, "chore: base work\n", base)
	}
	bad := commitAt(30, sessionTrailer, fork)
	commitAt(31, "Merge pull request\n", base, bad)

	assertOnlyTrailerCommit(t, root, &testCfg{depth: 5}, bad, 5)
}

// --since means "not reachable from that ref". The base tip can be newer than
// the branch's own commits, so reaching it must not end the walk.
func TestGitScan_SinceKeepsOlderBranchCommitsAfterMergingBase(t *testing.T) {
	root, commitAt := graphRepo(t)
	fork := commitAt(0, "chore: root\n")
	bad := commitAt(1, sessionTrailer, fork)
	older := commitAt(2, "chore: base work\n", fork)
	base := commitAt(10, "chore: newer base work\n", older)
	commitAt(11, "Merge main into feature\n", bad, base)

	assertOnlyTrailerCommit(t, root, &testCfg{since: base.String()}, bad, 2)
}

// The commits a shallow clone does have must be scanned even though the parents
// of the oldest one are absent.
func TestGitScan_ShallowCloneScansAvailableCommits(t *testing.T) {
	root, commitAt := graphRepo(t)
	missing := commitAt(0, "chore: root\n")
	boundary := commitAt(1, "chore: oldest available\n", missing)
	bad := commitAt(2, sessionTrailer, boundary)

	hex := missing.String()
	if err := os.Remove(filepath.Join(root, ".git", "objects", hex[:2], hex[2:])); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "shallow"), []byte(boundary.String()+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	assertOnlyTrailerCommit(t, root, &testCfg{}, bad, 2)
	assertOnlyTrailerCommit(t, root, &testCfg{depth: 1}, bad, 1)
	assertOnlyTrailerCommit(t, root, &testCfg{since: boundary.String()}, bad, 1)
}

func TestGitScan_DepthLimit(t *testing.T) {
	commits := make([]commit, 0, 10)
	for i := 0; i < 10; i++ {
		commits = append(commits, commit{
			msg:         "commit " + testutil.Itoa(i) + "\n",
			fileContent: testutil.Itoa(i),
			author:      "X", email: "x@example.com",
		})
	}
	root := makeRepo(t, commits)
	cfg := &testCfg{depth: 3}
	s := mustNewScanner(t, cfg)
	res, err := s.Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if res.CommitsScanned != 3 {
		t.Errorf("depth=3 should scan 3 commits; got %d", res.CommitsScanned)
	}
}

func contains(s, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func mustNewScanner(t *testing.T, cfg gitscan.Config) *gitscan.Scanner {
	t.Helper()
	s, err := gitscan.New(rules.DefaultRegistry(), cfg)
	if err != nil {
		t.Fatalf("gitscan.New: %v", err)
	}
	return s
}
