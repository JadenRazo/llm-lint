package report

import (
	"encoding/json"
	"io"

	"github.com/JadenRazo/llm-lint/internal/engine"
	"github.com/JadenRazo/llm-lint/internal/findings"
)

type JSONReporter struct {
	w      io.Writer
	closer io.Closer
	opts   Options
}

type jsonOutput struct {
	Tool     toolInfo           `json:"tool"`
	Scanned  scannedInfo        `json:"scanned"`
	Findings []findings.Finding `json:"findings"`
	Summary  findings.Summary   `json:"summary"`
	Baseline *baselineInfo      `json:"baseline,omitempty"`
}

type baselineInfo struct {
	Path    string `json:"path"`
	Loaded  bool   `json:"loaded"`
	Matched int    `json:"matched"`
	Stale   int    `json:"stale"`
}

type toolInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type scannedInfo struct {
	Files           int64  `json:"files"`
	FilesWalked     int64  `json:"files_walked"`
	BytesRead       int64  `json:"bytes_read"`
	FilesUnreadable int64  `json:"files_unreadable,omitempty"`
	Commits         int    `json:"commits"`
	DurationMS      int64  `json:"duration_ms"`
	GitShallow      bool   `json:"git_shallow,omitempty"`
	GitSkipped      bool   `json:"git_skipped,omitempty"`
	GitSkippedNote  string `json:"git_skipped_note,omitempty"`
	SinceUnresolved string `json:"since_unresolved,omitempty"`
	PullRequest     int    `json:"pull_request,omitempty"`
	PullRequestNote string `json:"pull_request_note,omitempty"`
}

func (r *JSONReporter) Write(res *engine.Result) error {
	if r.closer != nil {
		defer r.closer.Close()
	}
	out := jsonOutput{
		Tool: toolInfo{Name: "llm-lint", Version: r.opts.Version},
		Scanned: scannedInfo{
			Files:           res.FilesScanned,
			FilesWalked:     res.FilesWalked,
			BytesRead:       res.BytesRead,
			FilesUnreadable: res.FilesUnreadable,
			Commits:         res.CommitsScanned,
			DurationMS:      res.DurationMS,
			GitShallow:      res.GitShallow,
			GitSkipped:      res.GitSkipped,
			GitSkippedNote:  res.GitSkippedNote,
			SinceUnresolved: res.SinceUnresolved,
			PullRequest:     res.PullRequest,
			PullRequestNote: res.PullRequestNote,
		},
		Findings: res.Findings,
		Summary:  res.Summary,
	}
	if out.Findings == nil {
		out.Findings = []findings.Finding{}
	}
	if res.BaselineLoaded || res.BaselinedCount > 0 || res.StaleBaselineCount > 0 {
		out.Baseline = &baselineInfo{
			Path:    res.BaselinePath,
			Loaded:  res.BaselineLoaded,
			Matched: res.BaselinedCount,
			Stale:   res.StaleBaselineCount,
		}
	}
	enc := json.NewEncoder(r.w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
