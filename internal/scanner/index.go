package scanner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"golang.org/x/sync/errgroup"

	"github.com/JadenRazo/llm-lint/internal/gitrepo"
	"github.com/JadenRazo/llm-lint/internal/progress"
	"github.com/JadenRazo/llm-lint/internal/rules"
)

// A worker opens the repository for itself, so there are only as many as the
// index is worth.
const (
	maxIndexWorkers  = 8
	entriesPerWorker = 128
)

// readBlob reads a full blob from the object store, returning an error for
// any failure (missing object, reader error, short read) so callers can
// count the file as unreadable instead of silently treating it as clean.
func readBlob(repo *gitrepo.Repo, hash plumbing.Hash) ([]byte, error) {
	blob, err := repo.BlobObject(hash)
	if err != nil {
		return nil, err
	}
	rc, err := blob.Reader()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// ScanIndex walks the git index instead of the working tree. It scans the
// staged blob bytes for content rules, so a user who fixed a file but did
// not stage the fix still sees the staged-bad version flagged. Trailer and
// message rules do not apply (no commit yet at pre-commit time) — the
// engine layer is responsible for not invoking gitscan in staged-only mode.
func (s *Scanner) ScanIndex(ctx context.Context, root string, prog *progress.Reporter) ([]rules.Match, Stats, error) {
	var stats Stats

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, stats, err
	}

	repo, err := gitrepo.Open(absRoot)
	if err != nil {
		return nil, stats, fmt.Errorf("open repo: %w", err)
	}
	defer repo.Close()

	if _, err := repo.Worktree(); err != nil {
		if errors.Is(err, git.ErrIsBareRepository) {
			return nil, stats, fmt.Errorf("staged-only requires a worktree (bare repo not supported)")
		}
		return nil, stats, fmt.Errorf("worktree: %w", err)
	}

	idx, err := repo.Storer.Index()
	if err != nil {
		return nil, stats, fmt.Errorf("read index: %w", err)
	}

	var entries []*index.Entry
	for _, e := range idx.Entries {
		// Symlinks get path rules only: the blob is the target's name.
		if e.Mode != filemode.Regular && e.Mode != filemode.Executable && e.Mode != filemode.Symlink {
			continue
		}
		if !s.cfg.IsIgnored(e.Name) {
			entries = append(entries, e)
		}
	}

	var (
		mu      sync.Mutex
		matches []rules.Match
		next    atomic.Int64
	)
	workers := min(maxIndexWorkers, runtime.GOMAXPROCS(0), 1+len(entries)/entriesPerWorker)
	g, ctx := errgroup.WithContext(ctx)
	for range workers {
		g.Go(func() error {
			// go-git reads a pack through one shared file position. Workers
			// that share a repository get each other's bytes, and blobs then
			// count as unreadable.
			repo, err := gitrepo.Open(absRoot)
			if err != nil {
				return fmt.Errorf("open repo: %w", err)
			}
			defer repo.Close()

			var local []rules.Match
			for {
				i := int(next.Add(1)) - 1
				if i >= len(entries) {
					break
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				local = append(local, s.scanEntry(repo, entries[i], &stats)...)
				prog.IncFile()
			}
			mu.Lock()
			defer mu.Unlock()
			matches = append(matches, local...)
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return matches, stats, err
	}
	return matches, stats, nil
}

func (s *Scanner) scanEntry(repo *gitrepo.Repo, entry *index.Entry, stats *Stats) []rules.Match {
	atomic.AddInt64(&stats.FilesWalked, 1)
	atomic.AddInt64(&stats.FilesScanned, 1)

	matches := s.applyPathRules(entry.Name)
	if entry.Mode == filemode.Symlink || len(s.contentRules) == 0 || int64(entry.Size) > maxContentSize {
		return matches
	}
	data, err := readBlob(repo, entry.Hash)
	if err != nil {
		// A truncated or unreadable blob must not pass as clean.
		atomic.AddInt64(&stats.FilesUnreadable, 1)
		return matches
	}
	atomic.AddInt64(&stats.BytesRead, int64(len(data)))
	return append(matches, s.applyContentRules(entry.Name, data)...)
}
