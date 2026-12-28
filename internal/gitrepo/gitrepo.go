// Package gitrepo opens repositories for reading.
package gitrepo

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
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
	for _, dir := range borrowedStores(dot) {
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
	return filesystem.NewStorageWithOptions(fs, cache.NewObjectLRUDefault(), filesystem.Options{KeepDescriptors: true})
}

// borrowedStores returns the repositories that a clone made with --shared or
// --reference takes objects from.
func borrowedStores(dot billy.Filesystem) []string {
	f, err := dot.Open(dot.Join("objects", "info", "alternates"))
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil
	}
	var dirs []string
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		objects := filepath.FromSlash(line)
		if !filepath.IsAbs(objects) {
			objects = filepath.Join(dot.Root(), "objects", objects)
		}
		dirs = append(dirs, filepath.Dir(objects))
	}
	return dirs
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
