package scanner

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/go-git/go-billy/v5/osfs"
	"github.com/go-git/go-git/v5/plumbing/format/gitignore"

	"github.com/JadenRazo/llm-lint/internal/gitrepo"
)

// ignoreFilter decides which paths of a working tree a scan skips because of
// .gitignore. Git applies ignore rules to untracked files only: a file that was
// tracked first, or force-added, still ships with the repository. So a tracked
// path is always scanned, and only the others are compared with the patterns.
//
// That order also makes a clean checkout cheap. Reading the patterns takes a
// walk of the whole tree, so it waits until there is an untracked path to
// compare.
//
// The nil filter skips nothing. It is safe for concurrent use.
type ignoreFilter struct {
	// files holds every path in the git index and dirs every directory above
	// one. Both are empty if the index cannot be read (no commits yet,
	// unsupported extension); the scan then relies on .gitignore alone.
	files map[string]struct{}
	dirs  map[string]struct{}

	patterns func() gitignore.Matcher
	// ignoredDirs caches whether a directory, or one above it, is ignored.
	ignoredDirs sync.Map // string -> bool
}

// newIgnoreFilter returns nil if absRoot is not the top of a git checkout.
func newIgnoreFilter(absRoot string) *ignoreFilter {
	if _, err := os.Stat(filepath.Join(absRoot, ".git")); err != nil {
		return nil
	}
	f := &ignoreFilter{
		files: map[string]struct{}{},
		dirs:  map[string]struct{}{},
		patterns: sync.OnceValue(func() gitignore.Matcher {
			// On a read error this keeps the patterns parsed so far: scanning
			// too much beats failing over a malformed .gitignore.
			patterns, _ := gitignore.ReadPatterns(osfs.New(absRoot), nil)
			return gitignore.NewMatcher(patterns)
		}),
	}
	f.loadIndex(absRoot)
	return f
}

func (f *ignoreFilter) loadIndex(absRoot string) {
	repo, err := gitrepo.Open(absRoot)
	if err != nil {
		return
	}
	defer repo.Close()
	idx, err := repo.Storer.Index()
	if err != nil {
		return
	}
	for _, e := range idx.Entries {
		f.files[e.Name] = struct{}{}
		// Entries are sorted, so the nearest known directory ends the climb.
		for dir := parentDir(e.Name); dir != ""; dir = parentDir(dir) {
			if _, known := f.dirs[dir]; known {
				break
			}
			f.dirs[dir] = struct{}{}
		}
	}
}

// skipDir reports whether the walk can prune a directory. One that holds a
// tracked file is always entered.
func (f *ignoreFilter) skipDir(rel string) bool {
	if f == nil || rel == "." {
		return false
	}
	if _, tracked := f.dirs[rel]; tracked {
		return false
	}
	return f.dirIgnored(rel)
}

func (f *ignoreFilter) skipFile(rel string) bool {
	if f == nil {
		return false
	}
	if _, tracked := f.files[rel]; tracked {
		return false
	}
	// The walk enters an ignored directory for its tracked files. That must not
	// expose the untracked files next to them.
	return f.dirIgnored(parentDir(rel)) || f.patterns().Match(strings.Split(rel, "/"), false)
}

func (f *ignoreFilter) dirIgnored(rel string) bool {
	if rel == "" {
		return false
	}
	if known, ok := f.ignoredDirs.Load(rel); ok {
		return known.(bool)
	}
	ignored := f.dirIgnored(parentDir(rel)) || f.patterns().Match(strings.Split(rel, "/"), true)
	f.ignoredDirs.Store(rel, ignored)
	return ignored
}

// parentDir returns the directory above a slash-separated path, or "" at the
// top.
func parentDir(rel string) string {
	i := strings.LastIndexByte(rel, '/')
	if i < 0 {
		return ""
	}
	return rel[:i]
}
