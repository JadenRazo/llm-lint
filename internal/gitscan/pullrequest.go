package gitscan

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/JadenRazo/llm-lint/internal/rules"
)

// Values of rules.Match.PRField.
const (
	PRFieldTitle       = "title"
	PRFieldDescription = "description"
)

// prSnippetMax bounds the matched line kept for reports. Description lines
// have no length limit of their own.
const prSnippetMax = 200

// PullRequest is the text of a pull request that a reader sees on the code
// host but that never appears in the working tree or in `git log`.
type PullRequest struct {
	Number int
	Title  string
	Body   string
}

// LoadPullRequestEvent reads the pull request from a GitHub Actions event
// payload (the file GITHUB_EVENT_PATH points at). It returns nil without an
// error when the event is not about a pull request. Reading the payload keeps
// the scan offline and needs no token.
func LoadPullRequestEvent(path string) (*PullRequest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read event payload: %w", err)
	}
	var ev struct {
		PullRequest *struct {
			Number int    `json:"number"`
			Title  string `json:"title"`
			Body   string `json:"body"` // null when empty, which decodes to ""
		} `json:"pull_request"`
	}
	if err := json.Unmarshal(data, &ev); err != nil {
		return nil, fmt.Errorf("parse event payload: %w", err)
	}
	if ev.PullRequest == nil || ev.PullRequest.Number <= 0 {
		return nil, nil
	}
	return &PullRequest{
		Number: ev.PullRequest.Number,
		Title:  ev.PullRequest.Title,
		Body:   ev.PullRequest.Body,
	}, nil
}

// ScanPullRequest applies the enabled trailer and message rules to the title
// and description. Every line counts as a possible trailer, not only the last
// paragraph as in a commit: tools append their footer below existing trailers.
func (s *Scanner) ScanPullRequest(pr *PullRequest) []rules.Match {
	if pr == nil {
		return nil
	}
	var out []rules.Match
	check := func(field string, lineNo int, line string) {
		// As in a commit, a line that a trailer rule reports is not reported
		// again by a message rule.
		set, hits := s.trailers, s.trailers.lines.Find([]byte(line))
		if len(hits) == 0 {
			set, hits = s.messages, s.messages.lines.Find([]byte(line))
		}
		for _, h := range hits {
			out = append(out, rules.Match{
				Rule:     set.rules[h.Group],
				PRNumber: pr.Number,
				PRField:  field,
				Line:     lineNo,
				Snippet:  prSnippet(line),
			})
		}
	}
	check(PRFieldTitle, 0, pr.Title)
	for i, line := range strings.Split(pr.Body, "\n") {
		// Descriptions edited in the browser use CRLF.
		check(PRFieldDescription, i+1, strings.TrimRight(line, "\r"))
	}
	return out
}

func prSnippet(line string) string {
	line = strings.TrimSpace(line)
	if r := []rune(line); len(r) > prSnippetMax {
		return string(r[:prSnippetMax]) + "…"
	}
	return line
}
