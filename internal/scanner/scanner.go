package scanner

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/saracen/walker"

	"github.com/JadenRazo/llm-lint/internal/match"
	"github.com/JadenRazo/llm-lint/internal/progress"
	"github.com/JadenRazo/llm-lint/internal/rules"
)

const (
	// maxContentSize limits content rules only. Path rules need no more than
	// the name, so they apply to files of any size.
	maxContentSize  = 2 * 1024 * 1024
	binarySniffSize = 8 * 1024
)

type Config interface {
	IsRuleEnabled(id string) bool
	EffectiveSeverity(id string, def rules.Severity) rules.Severity
	IsIgnored(relPath string) bool
	// IsIgnoredDir reports whether a whole directory can be pruned
	// (e.g. "vendor/**" prunes the vendor directory itself).
	IsIgnoredDir(relDir string) bool
}

type Stats struct {
	FilesWalked  int64
	FilesScanned int64
	BytesRead    int64
	// FilesUnreadable counts files that matched the scan filters but could
	// not be read. Surfaced in reports so an unreadable file is
	// distinguishable from a clean one.
	FilesUnreadable int64
}

type Scanner struct {
	cfg          Config
	pathRules    []rules.Rule
	paths        *match.Paths
	contentRules []rules.Rule
	content      *match.Lines
}

func New(cfg Config, allRules map[string]rules.Rule) (*Scanner, error) {
	s := &Scanner{cfg: cfg}
	var globs, patterns [][]string
	for _, r := range allRules {
		if !cfg.IsRuleEnabled(r.ID) {
			continue
		}
		switch r.Kind {
		case rules.KindPath:
			s.pathRules = append(s.pathRules, applySeverity(r, cfg))
			globs = append(globs, r.PathGlobs)
		case rules.KindContent:
			s.contentRules = append(s.contentRules, applySeverity(r, cfg))
			patterns = append(patterns, r.ContentPatterns)
		}
	}
	content, err := match.NewLines(patterns)
	if err != nil {
		return nil, err
	}
	s.content = content
	s.paths = match.NewPaths(globs)
	return s, nil
}

func (s *Scanner) Scan(root string) ([]rules.Match, Stats, error) {
	return s.ScanWithProgress(context.Background(), root, nil)
}

func (s *Scanner) ScanWithProgress(ctx context.Context, root string, prog *progress.Reporter) ([]rules.Match, Stats, error) {
	var stats Stats
	var (
		mu      sync.Mutex
		matches []rules.Match
	)

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, stats, err
	}

	ignored := newIgnoreFilter(absRoot)

	walkFn := func(path string, info os.FileInfo) error {
		if filepath.Base(path) == ".git" {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil // a linked worktree or submodule has a file here
		}
		if info.IsDir() {
			rel, _ := filepath.Rel(absRoot, path)
			relSlash := filepath.ToSlash(rel)
			if rel != "." && s.cfg.IsIgnoredDir(relSlash) {
				return filepath.SkipDir
			}
			if ignored.skipDir(relSlash) {
				return filepath.SkipDir
			}
			return nil
		}
		// A symlink is published under its own name, so path rules apply to it.
		// It is never followed: its content belongs to the target.
		regular := info.Mode().IsRegular()
		if !regular && info.Mode()&os.ModeSymlink == 0 {
			return nil
		}

		atomic.AddInt64(&stats.FilesWalked, 1)

		rel, err := filepath.Rel(absRoot, path)
		if err != nil {
			atomic.AddInt64(&stats.FilesUnreadable, 1)
			return nil
		}
		rel = filepath.ToSlash(rel)
		if s.cfg.IsIgnored(rel) {
			return nil
		}
		if ignored.skipFile(rel) {
			return nil
		}

		atomic.AddInt64(&stats.FilesScanned, 1)
		prog.IncFile()

		fileMatches := s.applyPathRules(rel)
		if regular && len(s.contentRules) > 0 && info.Size() <= maxContentSize {
			contentMatches, n, readErr := s.scanContent(path, rel, info.Size())
			if readErr != nil {
				atomic.AddInt64(&stats.FilesUnreadable, 1)
			}
			fileMatches = append(fileMatches, contentMatches...)
			atomic.AddInt64(&stats.BytesRead, n)
		}

		if len(fileMatches) > 0 {
			mu.Lock()
			matches = append(matches, fileMatches...)
			mu.Unlock()
		}
		return nil
	}

	errCb := walker.WithErrorCallback(func(_ string, err error) error {
		if os.IsPermission(err) || os.IsNotExist(err) {
			return nil
		}
		return err
	})

	if err := walker.WalkWithContext(ctx, absRoot, walkFn, errCb); err != nil {
		return nil, stats, err
	}
	return matches, stats, nil
}

func (s *Scanner) applyPathRules(rel string) []rules.Match {
	var out []rules.Match
	for _, i := range s.paths.Find(rel) {
		out = append(out, rules.Match{Rule: s.pathRules[i], Path: rel})
	}
	return out
}

// readBuffers recycles file buffers, so a scan does not allocate as much memory
// as the repository is large.
var readBuffers = sync.Pool{New: func() any { return new(bytes.Buffer) }}

func (s *Scanner) scanContent(absPath, rel string, size int64) ([]rules.Match, int64, error) {
	if size == 0 {
		return nil, 0, nil
	}
	f, err := os.Open(absPath)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()

	buf := readBuffers.Get().(*bytes.Buffer)
	defer readBuffers.Put(buf)
	buf.Reset()

	// The start of a file is enough to tell that it is binary.
	n, err := buf.ReadFrom(io.LimitReader(f, binarySniffSize))
	if err != nil {
		return nil, n, err
	}
	if isBinary(buf.Bytes()) {
		return nil, n, nil
	}
	rest, err := buf.ReadFrom(f)
	n += rest
	if err != nil {
		return nil, n, err
	}
	return s.applyContentRules(rel, buf.Bytes()), n, nil
}

// applyContentRules runs the content rules against an in-memory buffer. Used by
// both filesystem (scanContent) and index (ScanIndex) iterators. Returns nil
// for binary content. The result does not alias data.
func (s *Scanner) applyContentRules(rel string, data []byte) []rules.Match {
	if isBinary(data) {
		return nil
	}
	var out []rules.Match
	for _, h := range s.content.Find(data) {
		out = append(out, rules.Match{
			Rule:    s.contentRules[h.Group],
			Path:    rel,
			Line:    h.Line,
			Snippet: trim(string(h.Text)),
		})
	}
	return out
}

func isBinary(data []byte) bool {
	return bytes.IndexByte(data[:min(len(data), binarySniffSize)], 0) >= 0
}

func trim(s string) string {
	s = strings.TrimRight(s, "\r")
	if len(s) > 200 {
		return s[:197] + "..."
	}
	return s
}

func applySeverity(r rules.Rule, cfg Config) rules.Rule {
	r.Severity = cfg.EffectiveSeverity(r.ID, r.Severity)
	return r
}
