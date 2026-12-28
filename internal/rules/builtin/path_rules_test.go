package builtin_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/JadenRazo/llm-lint/internal/rules"
	"github.com/JadenRazo/llm-lint/internal/testutil"

	_ "github.com/JadenRazo/llm-lint/internal/rules/builtin"
)

var pathCases = []struct {
	path string
	rule string
	want bool
}{
	{"CLAUDE.md", "LLM001", true},
	{"docs/CLAUDE.md", "LLM001", true},
	{"src/Claude.md", "LLM001", true},
	{"README.md", "LLM001", false},

	{".claude/settings.json", "LLM002", true},
	{"app/.claude/state.json", "LLM002", true},
	{"claude/settings.json", "LLM002", false},

	{"CLAUDE_NOTES.md", "LLM005", true},
	{"docs/CLAUDE_TODO.md", "LLM005", true},
	{".claude.local.md", "LLM005", true},
	{"claude.md", "LLM005", false},

	{".cursorrules", "LLM006", true},
	{"packages/api/.cursorrules", "LLM006", true},
	{".cursor/settings.json", "LLM006", true},
	{".cursorignore", "LLM006", true},
	{"cursorrules", "LLM006", false},

	{".github/copilot-instructions.md", "LLM007", true},
	{".github/copilot/extra.md", "LLM007", true},
	{".copilotignore", "LLM007", true},
	{".github/dependabot.yml", "LLM007", false},

	{".aider.conf.yml", "LLM008", true},
	{".aider.chat.history.md", "LLM008", true},
	{"src/.aider.input.history", "LLM008", true},
	{"aider.yaml", "LLM008", false},

	{".continue/config.yml", "LLM009", true},
	{".continuerc.json", "LLM009", true},

	{".codeium/cache.bin", "LLM010", true},
	{"codeium.toml", "LLM010", true},

	{".windsurfrules", "LLM011", true},
	{".windsurf/state.json", "LLM011", true},

	{"CLAUDE.local.md", "LLM005", true},
	{".cursorindexingignore", "LLM006", true},
	{".github/instructions/go.instructions.md", "LLM007", true},
	{".github/instructions/api/go.instructions.md", "LLM007", true},
	{"packages/a/.github/prompts/x.prompt.md", "LLM007", true},
	{".github/prompts/release.prompt.md", "LLM007", true},
	{".github/agents/triage.agent.md", "LLM007", true},
	{".github/instructions/README.md", "LLM007", false},

	{"GEMINI.md", "LLM017", true},
	{"packages/a/.gemini/settings.json", "LLM017", true},
	{"docs/gemini.md", "LLM017", false},

	{".codex/config.toml", "LLM018", true},
	{"AGENTS.override.md", "LLM018", true},
	{"AGENTS.md", "LLM018", false},

	{".clinerules", "LLM019", true},
	{".clinerules/style.md", "LLM019", true},
	{"app/.roo/rules/style.md", "LLM019", true},
	{".roorules-code", "LLM019", true},
	{".kiro/steering/product.md", "LLM019", true},
	{".junie/guidelines.md", "LLM019", true},
	{"opencode.json", "LLM019", true},
	{"WARP.md", "LLM019", true},
	{"AGENTS.md", "LLM019", false},
	{".agents/skills/a/SKILL.md", "LLM019", false},
	{"docs/warp.md", "LLM019", false},
	{"src/goose/main.go", "LLM019", false},

	{".mcp.json", "LLM015", true},
	{"sub/.mcp.json", "LLM015", true},
	{"mcp.json", "LLM015", false},
}

func TestPathGlobs(t *testing.T) {
	for _, tc := range pathCases {
		r, ok := rules.Get(tc.rule)
		if !ok {
			t.Fatalf("rule %s not registered", tc.rule)
		}
		matched := false
		for _, glob := range r.PathGlobs {
			ok, err := doublestar.Match(glob, tc.path)
			if err != nil {
				t.Fatalf("rule %s glob %q invalid: %v", tc.rule, glob, err)
			}
			if ok {
				matched = true
				break
			}
		}
		if matched != tc.want {
			t.Errorf("rule %s on path %q: got match=%v want=%v", tc.rule, tc.path, matched, tc.want)
		}
	}
}

// Otherwise --fix untracks a file that the next scan of the folder reports again.
func TestGitignoreEntriesCoverWhatTheRuleReports(t *testing.T) {
	root := testutil.InitRepo(t)
	for _, r := range rules.All() {
		if len(r.AutoFix.GitignorePatterns) == 0 {
			continue
		}
		ignore := strings.Join(r.AutoFix.GitignorePatterns, "\n") + "\n"
		if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(ignore), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, tc := range pathCases {
			if tc.rule != r.ID || !tc.want {
				continue
			}
			cmd := exec.CommandContext(t.Context(), "git", "-c", "core.ignorecase=true", "check-ignore", "-q", "--no-index", tc.path)
			cmd.Dir = root
			if err := cmd.Run(); err != nil {
				t.Errorf("%s: .gitignore entries %q do not cover %s: %v", r.ID, r.AutoFix.GitignorePatterns, tc.path, err)
			}
		}
	}
}

func TestRequiredRulesRegistered(t *testing.T) {
	required := []string{
		"LLM001", "LLM002", "LLM003", "LLM004", "LLM005",
		"LLM006", "LLM007", "LLM008", "LLM009", "LLM010",
		"LLM011", "LLM012", "LLM013", "LLM014", "LLM015",
	}
	for _, id := range required {
		if _, ok := rules.Get(id); !ok {
			t.Errorf("rule %s not registered", id)
		}
	}
}

func TestRulesHaveRemediation(t *testing.T) {
	for _, r := range rules.All() {
		if r.Remediation == "" {
			t.Errorf("rule %s has no Remediation", r.ID)
		}
		if r.Description == "" {
			t.Errorf("rule %s has no Description", r.ID)
		}
		if r.Title == "" {
			t.Errorf("rule %s has no Title", r.ID)
		}
	}
}

func TestLLM003RemediationMentionsClaudeSettings(t *testing.T) {
	r, ok := rules.Get("LLM003")
	if !ok {
		t.Fatal("LLM003 not registered")
	}
	const want = "~/.claude/settings.json"
	if !contains(r.Remediation, want) {
		t.Errorf("LLM003 remediation must reference %q; got:\n%s", want, r.Remediation)
	}
	if !contains(r.Remediation, "includeCoAuthoredBy") {
		t.Errorf("LLM003 remediation must reference includeCoAuthoredBy; got:\n%s", r.Remediation)
	}
}

func contains(haystack, needle string) bool {
	return len(haystack) > 0 && len(needle) > 0 && (indexOf(haystack, needle) >= 0)
}

func indexOf(haystack, needle string) int {
	hn, nn := len(haystack), len(needle)
	for i := 0; i+nn <= hn; i++ {
		if haystack[i:i+nn] == needle {
			return i
		}
	}
	return -1
}
