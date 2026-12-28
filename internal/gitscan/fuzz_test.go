package gitscan

import (
	"testing"

	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/JadenRazo/llm-lint/internal/rules"

	_ "github.com/JadenRazo/llm-lint/internal/rules/builtin"
)

type allRules struct{}

func (allRules) IsRuleEnabled(string) bool                                     { return true }
func (allRules) EffectiveSeverity(_ string, def rules.Severity) rules.Severity { return def }
func (allRules) HistoryDepth() int                                             { return 0 }
func (allRules) Since() string                                                 { return "" }

// FuzzApplyToCommit feeds arbitrary messages and identities to the commit
// rules. A panic there would end the whole scan.
//
//	go test ./internal/gitscan -fuzz=FuzzApplyToCommit -fuzztime=30s
func FuzzApplyToCommit(f *testing.F) {
	for _, seed := range []string{
		"",
		"\n",
		"feat: x\n\nCo-authored-by: Claude <noreply@anthropic.com>\n",
		"feat: x\r\n\r\nCo-authored-by: Claude <noreply@anthropic.com>\r\n",
		"Co-authored-by: Claude <noreply@anthropic.com>",
		":\n",
		"A:\n\nB:\n",
	} {
		f.Add(seed, "Alice", "alice@example.com")
	}
	s, err := New(rules.DefaultRegistry(), allRules{})
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, msg, name, email string) {
		res := &Result{}
		sig := object.Signature{Name: name, Email: email}
		s.applyToCommit(&object.Commit{Message: msg, Author: sig, Committer: sig}, res)
		seen := map[string]bool{}
		for _, m := range res.Matches {
			if seen[m.Rule.ID] {
				t.Fatalf("%s reported twice for one commit", m.Rule.ID)
			}
			seen[m.Rule.ID] = true
		}
	})
}
