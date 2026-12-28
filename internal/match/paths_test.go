package match

import (
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/bmatcuk/doublestar/v4"
)

var testGlobs = [][]string{
	{"CLAUDE.md", "**/CLAUDE.md"},
	{".claude/**", "**/.claude/**"},
	{"CLAUDE_*.md", "**/CLAUDE_*.md"},
	{".aider*", "**/.aider*"},
	{"**/.github/prompts/**/*.prompt.md"},
	{"**/{a,b/c}.txt", "*", "**/[xy]z", "a[/b]c"},
}

func TestPaths_AgreesWithDoublestar(t *testing.T) {
	parts := []string{
		"CLAUDE.md", ".claude", "CLAUDE_NOTES.md", ".aider.conf.yml", ".aider", ".github", "prompts",
		"x.prompt.md", "src", "a.txt", "b", "c.txt", "xz", "claude.md", "", "abc", "a", "c",
	}
	p := NewPaths(testGlobs)
	rng := rand.New(rand.NewSource(1))
	for range 20000 {
		var path []string
		for range 1 + rng.Intn(4) {
			path = append(path, parts[rng.Intn(len(parts))])
		}
		rel := strings.Join(path, "/")
		var want []int
		for g, globs := range testGlobs {
			for _, glob := range globs {
				if ok, _ := doublestar.Match(glob, rel); ok {
					want = append(want, g)
					break
				}
			}
		}
		if got := p.Find(rel); !reflect.DeepEqual(got, want) {
			t.Fatalf("%q: got %v want %v", rel, got, want)
		}
	}
}
