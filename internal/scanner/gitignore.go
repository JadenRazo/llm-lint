package scanner

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-git/go-billy/v5/osfs"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
)

// gitignoreMatcher wraps a gitignore.Matcher with the metadata we need to
// translate scanner-relative slash-paths into the path components the matcher
// expects.
type gitignoreMatcher struct {
	m gitignore.Matcher
}

// loadGitignoreMatcher returns a matcher seeded from the .git/info/exclude file
// and every .gitignore in the tree rooted at absRoot. Returns nil if absRoot is
// not a git repository (no .git entry at the root). On read errors we still
// return a best-effort matcher with whatever patterns we did parse — failing
// open is preferable to crashing the scan over a malformed .gitignore.
func loadGitignoreMatcher(absRoot string) *gitignoreMatcher {
	if _, err := os.Stat(filepath.Join(absRoot, ".git")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return nil
	}

	fs := osfs.New(absRoot)
	patterns, _ := gitignore.ReadPatterns(fs, nil)
	if len(patterns) == 0 {
		return nil
	}
	return &gitignoreMatcher{m: gitignore.NewMatcher(patterns)}
}

// match reports whether the given repo-relative slash-path is ignored by
// any in-tree .gitignore. Match decisions follow git's own precedence
// (later patterns override earlier ones, including negations).
//
// The matcher only consults .gitignore files in the working tree. Git itself
// keeps publishing a file that was tracked before (or force-added despite) its
// ignore entry, so callers must pair this with trackedIgnored before treating
// a match as "not shipped".
func (g *gitignoreMatcher) match(relSlash string, isDir bool) bool {
	if g == nil || relSlash == "" || relSlash == "." {
		return false
	}
	parts := strings.Split(relSlash, "/")
	return g.m.Match(parts, isDir)
}

// trackedIgnored records index entries that .gitignore would otherwise hide.
// Ignore rules only apply to untracked files, so these still ship with the
// repository and have to be scanned. The zero value (and nil) means "none".
type trackedIgnored struct {
	files map[string]struct{}
	// dirs holds every ancestor of a file in files: the walk must descend
	// into them even when the directory itself is ignored.
	dirs map[string]struct{}
	// ignoredDirs is the subset of dirs that .gitignore matches. Descending
	// into one exposes untracked siblings, which must stay skipped.
	ignoredDirs map[string]struct{}
}

// loadTrackedIgnored compares the git index with the ignore matcher. If the
// index cannot be read (no repository, no commits yet, unsupported index
// extension) it returns nil and the scan falls back to .gitignore alone.
func loadTrackedIgnored(absRoot string, gi *gitignoreMatcher) *trackedIgnored {
	if gi == nil {
		return nil
	}
	repo, err := git.PlainOpenWithOptions(absRoot, &git.PlainOpenOptions{EnableDotGitCommonDir: true})
	if err != nil {
		return nil
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return nil
	}

	t := &trackedIgnored{
		files:       map[string]struct{}{},
		dirs:        map[string]struct{}{},
		ignoredDirs: map[string]struct{}{},
	}
	for _, e := range idx.Entries {
		ancestors := parentDirs(e.Name)
		ignored := gi.match(e.Name, false)
		for _, dir := range ancestors {
			if gi.match(dir, true) {
				ignored = true
				t.ignoredDirs[dir] = struct{}{}
			}
		}
		if !ignored {
			continue
		}
		t.files[e.Name] = struct{}{}
		for _, dir := range ancestors {
			t.dirs[dir] = struct{}{}
		}
	}
	return t
}

func (t *trackedIgnored) hasFile(relSlash string) bool {
	if t == nil {
		return false
	}
	_, ok := t.files[relSlash]
	return ok
}

func (t *trackedIgnored) keepDir(relSlash string) bool {
	if t == nil {
		return false
	}
	_, ok := t.dirs[relSlash]
	return ok
}

// underIgnoredDir reports whether relSlash sits below an ignored directory the
// walk only entered because of a tracked sibling.
func (t *trackedIgnored) underIgnoredDir(relSlash string) bool {
	if t == nil || len(t.ignoredDirs) == 0 {
		return false
	}
	for _, dir := range parentDirs(relSlash) {
		if _, ok := t.ignoredDirs[dir]; ok {
			return true
		}
	}
	return false
}

// parentDirs returns every ancestor directory of a slash-separated path,
// outermost first: "a/b/c.txt" yields "a", "a/b".
func parentDirs(relSlash string) []string {
	var out []string
	for i := range relSlash {
		if relSlash[i] == '/' {
			out = append(out, relSlash[:i])
		}
	}
	return out
}
