package gitscan

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/JadenRazo/llm-lint/internal/gitrepo"
	"github.com/JadenRazo/llm-lint/internal/match"
	"github.com/JadenRazo/llm-lint/internal/progress"
	"github.com/JadenRazo/llm-lint/internal/rules"
)

type Config interface {
	IsRuleEnabled(id string) bool
	EffectiveSeverity(id string, def rules.Severity) rules.Severity
	HistoryDepth() int
	Since() string
}

type Result struct {
	Matches        []rules.Match
	CommitsScanned int
	Shallow        bool
	// SinceUnresolved holds the --since ref when it could not be resolved,
	// in which case the scan covered full history (bounded by depth).
	SinceUnresolved string
}

type Scanner struct {
	cfg        Config
	trailers   ruleSet
	messages   ruleSet
	identities ruleSet
}

// ruleSet pairs rules with a matcher in which group i belongs to rules[i].
type ruleSet struct {
	rules []rules.Rule
	lines *match.Lines
}

func New(allRules map[string]rules.Rule, cfg Config) (*Scanner, error) {
	s := &Scanner{cfg: cfg}
	for _, set := range []struct {
		dst      *ruleSet
		kind     rules.Kind
		patterns func(rules.Rule) []string
	}{
		{&s.trailers, rules.KindGitTrailer, func(r rules.Rule) []string { return r.TrailerPatterns }},
		{&s.messages, rules.KindGitMessage, func(r rules.Rule) []string { return r.MessagePatterns }},
		{&s.identities, rules.KindGitIdentity, func(r rules.Rule) []string { return r.IdentityPatterns }},
	} {
		var groups [][]string
		for _, r := range allRules {
			if r.Kind != set.kind || !cfg.IsRuleEnabled(r.ID) {
				continue
			}
			r.Severity = cfg.EffectiveSeverity(r.ID, r.Severity)
			set.dst.rules = append(set.dst.rules, r)
			groups = append(groups, set.patterns(r))
		}
		// An invalid pattern is an error: dropping it would disable the rule
		// without any sign of it.
		lines, err := match.NewLines(groups)
		if err != nil {
			return nil, err
		}
		set.dst.lines = lines
	}
	return s, nil
}

func (s *Scanner) Scan(root string) (*Result, error) {
	return s.ScanWithProgress(context.Background(), root, nil)
}

func (s *Scanner) ScanWithProgress(ctx context.Context, root string, prog *progress.Reporter) (*Result, error) {
	gitDir := filepath.Join(root, ".git")
	if _, err := os.Stat(gitDir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &Result{}, fmt.Errorf("not a git repository: %s", root)
		}
		return nil, err
	}

	repo, err := gitrepo.Open(root)
	if err != nil {
		return nil, fmt.Errorf("open repo: %w", err)
	}
	defer repo.Close()

	res := &Result{}

	if boundary, err := repo.Storer.Shallow(); err == nil && len(boundary) > 0 {
		res.Shallow = true
	}

	head, err := repo.Head()
	if err != nil {
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			// Empty repository (no commits yet): nothing to scan.
			return res, nil
		}
		return res, fmt.Errorf("resolve HEAD: %w", err)
	}

	var sinceHash *plumbing.Hash
	if since := s.cfg.Since(); since != "" {
		h, err := repo.ResolveRevision(plumbing.Revision(since))
		if err == nil {
			sinceHash = h
		} else {
			// Deliberate fallback to a full-history scan (never scan less
			// than asked), but surfaced so the user knows the boundary was
			// not honored.
			res.SinceUnresolved = since
		}
	}

	headCommit, err := repo.CommitObject(head.Hash())
	if err != nil {
		return res, fmt.Errorf("log: %w", err)
	}
	// Newest first across all parents. Following the first parent to the end
	// before visiting the second would let a merge commit (including the one CI
	// checks out for a pull request) spend the depth limit on old base history
	// without ever reaching the incoming commits.
	iter := object.NewCommitIterCTime(headCommit, excludedCommits(ctx, repo, sinceHash), nil)
	defer iter.Close()

	depth := s.cfg.HistoryDepth()
	scanned := 0
	prog.SetCommits(0, depth)
	err = iter.ForEach(func(c *object.Commit) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > 0 && scanned >= depth {
			return errStopIter
		}
		scanned++
		s.applyToCommit(c, res)
		if scanned%16 == 0 {
			prog.SetCommits(scanned, depth)
		}
		return nil
	})
	prog.SetCommits(scanned, depth)
	if err != nil && !errors.Is(err, errStopIter) {
		return res, err
	}
	res.CommitsScanned = scanned
	return res, nil
}

var errStopIter = errors.New("stop")

// excludedCommits returns the commits the walk must not visit: everything
// reachable from since, as in `git log since..HEAD`, and the parents missing at
// the edge of a shallow clone, which the iterator would otherwise fail to load.
func excludedCommits(ctx context.Context, repo *gitrepo.Repo, since *plumbing.Hash) map[plumbing.Hash]bool {
	excluded := map[plumbing.Hash]bool{}
	if boundary, err := repo.Storer.Shallow(); err == nil {
		for _, h := range boundary {
			c, err := repo.CommitObject(h)
			if err != nil {
				continue
			}
			for _, p := range c.ParentHashes {
				if repo.Storer.HasEncodedObject(p) != nil {
					excluded[p] = true
				}
			}
		}
	}
	if since == nil {
		return excluded
	}
	pending := []plumbing.Hash{*since}
	for len(pending) > 0 && ctx.Err() == nil { // the walk itself reports a cancelled ctx
		h := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if excluded[h] {
			continue
		}
		excluded[h] = true
		if c, err := repo.CommitObject(h); err == nil {
			pending = append(pending, c.ParentHashes...)
		}
	}
	return excluded
}

// applyToCommit reports each rule at most once per commit.
func (s *Scanner) applyToCommit(c *object.Commit, res *Result) {
	msg := []byte(c.Message)
	report := func(set ruleSet, hits []match.Hit, skip map[int]bool) map[int]bool {
		if len(hits) == 0 {
			return nil
		}
		lines := map[int]bool{}
		reported := -1
		for _, h := range hits {
			lines[h.Line] = true
			if h.Group == reported || skip[h.Line] {
				continue
			}
			reported = h.Group
			res.Matches = append(res.Matches, rules.Match{
				Rule:      set.rules[h.Group],
				CommitSHA: c.Hash.String(),
				CommitMsg: firstLine(c.Message),
				Author:    identity(c.Author),
				Snippet:   strings.TrimRight(string(h.Text), "\r"),
			})
		}
		return lines
	}

	// Every line counts, not only the last paragraph, which is all Git treats
	// as trailers: a squash merge keeps the trailers of each squashed commit in
	// the middle of its message.
	trailerLines := report(s.trailers, s.trailers.lines.Find(msg), nil)
	report(s.messages, s.messages.lines.Find(msg), trailerLines)

	people := identity(c.Author) + "\n" + identity(c.Committer)
	before := len(res.Matches)
	report(s.identities, s.identities.lines.Find([]byte(people)), nil)
	for i := before; i < len(res.Matches); i++ {
		// Name the account that matched, which can be the committer.
		res.Matches[i].Author = res.Matches[i].Snippet
	}
}

func identity(sig object.Signature) string {
	return fmt.Sprintf("%s <%s>", sig.Name, sig.Email)
}

func firstLine(msg string) string {
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		return msg[:i]
	}
	return msg
}
