package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/JadenRazo/llm-lint/internal/baseline"
	"github.com/JadenRazo/llm-lint/internal/config"
	"github.com/JadenRazo/llm-lint/internal/findings"
	"github.com/JadenRazo/llm-lint/internal/gitscan"
	"github.com/JadenRazo/llm-lint/internal/progress"
	"github.com/JadenRazo/llm-lint/internal/rules"
	"github.com/JadenRazo/llm-lint/internal/scanner"
)

type Result struct {
	Findings     []findings.Finding `json:"findings"`
	Summary      findings.Summary   `json:"summary"`
	FilesScanned int64              `json:"files_scanned"`
	// FilesWalked counts every regular file the walker visited, including
	// ones the ignore rules filtered out; BytesRead is the total content
	// read for content-rule matching. Together they explain what a scan
	// actually cost, not just what it kept.
	FilesWalked     int64  `json:"files_walked"`
	BytesRead       int64  `json:"bytes_read"`
	FilesUnreadable int64  `json:"files_unreadable,omitempty"`
	CommitsScanned  int    `json:"commits_scanned"`
	DurationMS      int64  `json:"duration_ms"`
	GitShallow      bool   `json:"git_shallow,omitempty"`
	GitSkipped      bool   `json:"git_skipped,omitempty"`
	GitSkippedNote  string `json:"git_skipped_note,omitempty"`
	SinceUnresolved string `json:"since_unresolved,omitempty"`
	// PullRequest is the number of the pull request whose title and
	// description were scanned; 0 when none was.
	PullRequest        int    `json:"pull_request,omitempty"`
	PullRequestNote    string `json:"pull_request_note,omitempty"`
	BaselinePath       string `json:"baseline_path,omitempty"`
	BaselineLoaded     bool   `json:"baseline_loaded,omitempty"`
	BaselinedCount     int    `json:"baselined_count,omitempty"`
	StaleBaselineCount int    `json:"stale_baseline_count,omitempty"`
}

type Engine struct {
	allRules map[string]rules.Rule
	cfg      *config.Config
	prog     *progress.Reporter
	prEvent  string
}

func New(allRules map[string]rules.Rule, cfg *config.Config) *Engine {
	return &Engine{allRules: allRules, cfg: cfg}
}

// WithProgress wires a progress reporter that ticks during scan.
// Pass nil (or skip) to disable.
func (e *Engine) WithProgress(p *progress.Reporter) *Engine {
	e.prog = p
	return e
}

// WithPullRequestEvent sets the GitHub Actions event payload to read the pull
// request title and description from. An empty path skips that check.
func (e *Engine) WithPullRequestEvent(path string) *Engine {
	e.prEvent = path
	return e
}

// Run scans with a background context. Prefer RunContext in command paths.
func (e *Engine) Run(root string) (*Result, error) {
	return e.RunContext(context.Background(), root)
}

func (e *Engine) RunContext(ctx context.Context, root string) (*Result, error) {
	start := time.Now()
	res := &Result{}

	if e.prog != nil {
		defer e.prog.Done()
	}

	// The two scans read different things, so they run side by side.
	historyCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	history := make(chan historyResult, 1)
	scanHistory := e.cfg.GitEnabled() && !e.cfg.StagedOnly()
	if scanHistory {
		gs, err := gitscan.New(e.allRules, e.cfg)
		if err != nil {
			return nil, fmt.Errorf("gitscan init: %w", err)
		}
		go func() {
			r, err := gs.ScanWithProgress(historyCtx, root, e.prog)
			history <- historyResult{r, err}
		}()
	}

	if e.cfg.FilesystemEnabled() {
		if err := e.scanFiles(ctx, root, res); err != nil {
			if scanHistory {
				cancel()
				<-history
			}
			return nil, err
		}
	}

	if scanHistory {
		if e.prog != nil {
			e.prog.Phase("git")
		}
		h := <-history
		if h.err != nil {
			res.GitSkipped = true
			res.GitSkippedNote = h.err.Error()
		} else {
			res.GitShallow = h.res.Shallow
			res.CommitsScanned = h.res.CommitsScanned
			res.SinceUnresolved = h.res.SinceUnresolved
			for _, m := range h.res.Matches {
				res.Findings = append(res.Findings, findings.FromMatch(m))
			}
		}
	}

	// A canceled scan has not seen everything, so it must not pass as clean.
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if e.prEvent != "" && e.cfg.PullRequestEnabled() && !e.cfg.StagedOnly() {
		if err := e.scanPullRequest(res); err != nil {
			return nil, err
		}
	}

	findings.Sort(res.Findings)

	if e.cfg.BaselineEnabled() {
		bp := baseline.ResolvePath(e.cfg.BaselinePath(), root)
		res.BaselinePath = bp
		doc, err := baseline.Load(bp)
		if err != nil {
			return nil, fmt.Errorf("baseline load: %w", err)
		}
		if doc != nil {
			res.BaselineLoaded = true
			stats := baseline.Apply(res.Findings, doc)
			res.BaselinedCount = stats.Matched
			res.StaleBaselineCount = len(stats.Stale)
		}
	}

	res.Summary = findings.Summarize(res.Findings)
	res.DurationMS = time.Since(start).Milliseconds()
	return res, nil
}

type historyResult struct {
	res *gitscan.Result
	err error
}

func (e *Engine) scanFiles(ctx context.Context, root string, res *Result) error {
	s, err := scanner.New(e.cfg, e.allRules)
	if err != nil {
		return fmt.Errorf("scanner init: %w", err)
	}
	if e.prog != nil {
		e.prog.Phase("files")
	}
	scan := s.ScanWithProgress
	if e.cfg.StagedOnly() {
		scan = s.ScanIndex
	}
	matches, stats, err := scan(ctx, root, e.prog)
	if err != nil {
		return fmt.Errorf("scan: %w", err)
	}
	for _, m := range matches {
		res.Findings = append(res.Findings, findings.FromMatch(m))
	}
	res.FilesScanned = stats.FilesScanned
	res.FilesWalked = stats.FilesWalked
	res.BytesRead = stats.BytesRead
	res.FilesUnreadable = stats.FilesUnreadable
	return nil
}

// scanPullRequest checks the text of the pull request in the event payload. An
// unreadable payload is reported in the result instead of failing the scan, as
// for a git history that cannot be read.
func (e *Engine) scanPullRequest(res *Result) error {
	pr, err := gitscan.LoadPullRequestEvent(e.prEvent)
	if err != nil {
		res.PullRequestNote = err.Error()
		return nil
	}
	if pr == nil {
		return nil
	}
	s, err := gitscan.New(e.allRules, e.cfg)
	if err != nil {
		return fmt.Errorf("pull request scan init: %w", err)
	}
	res.PullRequest = pr.Number
	for _, m := range s.ScanPullRequest(pr) {
		res.Findings = append(res.Findings, findings.FromMatch(m))
	}
	return nil
}

// ValidateFailOn rejects --fail-on values the CLI doesn't recognize before
// they reach ExceedsThreshold (where unknown strings rank as 0 and silently
// trip on every finding). Lives here, not in internal/rules, because the
// engine package owns the same set of valid strings via ExceedsThreshold.
func ValidateFailOn(s string) error {
	switch s {
	case "error", "warning", "info", "none":
		return nil
	default:
		return fmt.Errorf("invalid --fail-on %q (want error|warning|info|none)", s)
	}
}

func ExceedsThreshold(r *Result, failOn string) bool {
	threshold := rules.Severity(failOn).Rank()
	if failOn == "" || failOn == "none" {
		return false
	}
	for _, f := range r.Findings {
		if f.Baselined {
			continue
		}
		if f.Severity.Rank() >= threshold {
			return true
		}
	}
	return false
}
