// Package gitrepo opens repositories for reading.
package gitrepo

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/osfs"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// Repo is an open repository. Close releases its pack files.
//
// A Repo is not safe for concurrent use: reads of packed objects share one file
// position. Open one per goroutine.
type Repo struct {
	*git.Repository
	stores []*filesystem.Storage
}

// Open opens the repository whose worktree or bare directory is root.
//
// It follows the commondir file of a linked worktree. Without that, branches
// and objects, which live in the main checkout, look absent, and the worktree
// reads as a repository without commits.
func Open(root string) (*Repo, error) {
	found, err := git.PlainOpenWithOptions(root, &git.PlainOpenOptions{EnableDotGitCommonDir: true})
	if err != nil {
		return nil, err
	}
	base, ok := found.Storer.(*filesystem.Storage)
	if !ok {
		return nil, fmt.Errorf("unexpected repository storage %T", found.Storer)
	}
	dot := base.Filesystem()

	main := openStore(dot)
	s := &storer{Storage: main}
	for _, dir := range borrowedStores(dot.Root()) {
		s.borrowed = append(s.borrowed, openStore(osfs.New(dir)))
	}
	repo := &Repo{stores: append(s.borrowed, main)}

	var tree billy.Filesystem // stays nil for a bare repository
	if wt, err := found.Worktree(); err == nil {
		tree = wt.Filesystem
	}
	repo.Repository, err = git.Open(s, tree)
	if err != nil {
		_ = repo.Close()
		return nil, err
	}
	return repo, nil
}

// Close releases the open pack files.
func (r *Repo) Close() error {
	var errs []error
	for _, s := range r.stores {
		errs = append(errs, s.Close())
	}
	return errors.Join(errs...)
}

// openStore keeps pack files open until Close. The default is to reopen the
// pack for every object, which costs more than reading a commit does.
func openStore(fs billy.Filesystem) *filesystem.Storage {
	return filesystem.NewStorageWithOptions(ownObjects{fs}, cache.NewObjectLRUDefault(), filesystem.Options{KeepDescriptors: true})
}

// ownObjects hides the list of borrowed stores from the git library, which
// would follow a store that borrows from itself without end.
type ownObjects struct{ billy.Filesystem }

func (fs ownObjects) Open(name string) (billy.File, error) {
	if filepath.ToSlash(name) == "objects/info/alternates" {
		return nil, os.ErrNotExist
	}
	f, err := fs.Filesystem.Open(name)
	if err != nil {
		return nil, err
	}
	if _, ok := f.(interface{ Stat() (os.FileInfo, error) }); ok {
		return f, nil // the git library checks more if there is a Stat, so it must not get lost
	}
	if dir, base := path.Split(filepath.ToSlash(name)); dir == "objects/pack/" && path.Ext(base) == ".idx" {
		return indexFile{f, bufio.NewReader(f)}, nil
	}
	return f, nil
}

// indexFile is the index of a pack. The git library reads it from start to end in
// hundreds of small pieces, for which a buffer saves time.
type indexFile struct {
	billy.File
	buf *bufio.Reader
}

func (f indexFile) Read(b []byte) (int, error) { return f.buf.Read(b) }

// maxBorrowDepth is how far Git follows stores that borrow from each other.
const maxBorrowDepth = 5

// borrowedStores returns the Git directories that a clone made with --shared or
// --reference takes objects from, including those they borrow from in turn.
func borrowedStores(gitDir string) []string {
	var dirs []string
	level := []string{filepath.Join(commonDir(gitDir), "objects")}
	seen := map[string]bool{realPath(level[0]): true}
	for range maxBorrowDepth {
		var next []string
		for _, objects := range level {
			for _, dir := range alternates(objects) {
				if id := realPath(dir); !seen[id] {
					seen[id] = true
					next = append(next, dir)
					dirs = append(dirs, filepath.Dir(dir))
				}
			}
		}
		level = next
	}
	return dirs
}

// commonDir returns the main Git directory of a linked worktree, which holds
// the objects, or gitDir itself.
func commonDir(gitDir string) string {
	dir := strings.TrimSpace(string(readRegular(filepath.Join(gitDir, "commondir"))))
	switch {
	case dir == "":
		return gitDir
	case filepath.IsAbs(dir):
		return dir
	}
	return filepath.Join(gitDir, dir)
}

// alternates lists the object directories that objects borrows from.
func alternates(objects string) []string {
	var dirs []string
	for line := range strings.Lines(string(readRegular(filepath.Join(objects, "info", "alternates")))) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		dir := filepath.FromSlash(line)
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(objects, dir)
		}
		dirs = append(dirs, dir)
	}
	return dirs
}

// readRegular returns the content of a regular file, or nil. Opening a named
// pipe would block.
func readRegular(path string) []byte {
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return data
}

func realPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}

// storer looks for objects in the borrowed stores before its own. The git
// library can do this too, but it reads a borrowed store from scratch for every
// object, which takes minutes on a history of ten thousand commits.
type storer struct {
	*filesystem.Storage
	borrowed []*filesystem.Storage
}

func (s *storer) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	for _, b := range s.borrowed {
		if obj, err := b.EncodedObject(t, h); err == nil {
			return obj, nil
		}
	}
	return s.Storage.EncodedObject(t, h)
}

func (s *storer) HasEncodedObject(h plumbing.Hash) error {
	for _, b := range s.borrowed {
		if b.HasEncodedObject(h) == nil {
			return nil
		}
	}
	return s.Storage.HasEncodedObject(h)
}

// HashesWithPrefix lets a shortened commit ID name a borrowed commit.
func (s *storer) HashesWithPrefix(prefix []byte) ([]plumbing.Hash, error) {
	hashes, err := s.Storage.HashesWithPrefix(prefix)
	if err != nil {
		return nil, err
	}
	for _, b := range s.borrowed {
		more, err := b.HashesWithPrefix(prefix)
		if err != nil {
			continue // as for a borrowed store that cannot be read
		}
		for _, h := range more {
			if !slices.Contains(hashes, h) {
				hashes = append(hashes, h)
			}
		}
	}
	return hashes, nil
}
