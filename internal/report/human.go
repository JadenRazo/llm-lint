package report

import (
	"fmt"
	"io"
	"os"

	"github.com/fatih/color"

	"github.com/JadenRazo/llm-lint/internal/engine"
	"github.com/JadenRazo/llm-lint/internal/findings"
	"github.com/JadenRazo/llm-lint/internal/rules"
	"github.com/JadenRazo/llm-lint/internal/textutil"
)

type HumanReporter struct {
	w      io.Writer
	closer io.Closer
	opts   Options
}

func (r *HumanReporter) Write(res *engine.Result) error {
	if r.closer != nil {
		defer r.closer.Close()
	}

	useColor := !r.opts.NoColor && os.Getenv("NO_COLOR") == "" && textutil.IsTTY(r.w)
	c := newColors(useColor)

	scanned := fmt.Sprintf("%d files + %d commits", res.FilesScanned, res.CommitsScanned)
	if res.PullRequest > 0 {
		scanned += fmt.Sprintf(" + the text of PR #%d", res.PullRequest)
	}
	header := fmt.Sprintf("llm-lint %s  scanned %s in %dms", r.opts.Version, scanned, res.DurationMS)
	fmt.Fprintln(r.w, c.dim(header))

	if res.GitShallow {
		fmt.Fprintln(r.w, c.warn("note: shallow clone detected — git-history rules ran on partial history."))
	}
	if res.GitSkipped && res.GitSkippedNote != "" {
		fmt.Fprintln(r.w, c.dim("note: git scan skipped: "+res.GitSkippedNote))
	}
	if res.PullRequestNote != "" {
		fmt.Fprintln(r.w, c.warn("warning: pull request title and description were not scanned: "+res.PullRequestNote))
	}
	if res.FilesUnreadable > 0 {
		fmt.Fprintln(r.w, c.warn(fmt.Sprintf("warning: %d files could not be read and were not scanned", res.FilesUnreadable)))
	}
	if res.SinceUnresolved != "" {
		fmt.Fprintln(r.w, c.warn(fmt.Sprintf("warning: --since ref %q could not be resolved; scanned full history instead", res.SinceUnresolved)))
	}
	if res.BaselineLoaded {
		fmt.Fprintln(r.w, c.dim(fmt.Sprintf("baseline: %s (%d matched)", res.BaselinePath, res.BaselinedCount)))
	}
	fmt.Fprintln(r.w)

	if len(res.Findings) == 0 {
		fmt.Fprintln(r.w, c.ok("no findings"))
		return nil
	}

	grouped := groupByRule(res.Findings)
	for _, g := range grouped {
		first := g[0]
		glyph, sevText := severityGlyph(first.Severity, c)
		fmt.Fprintf(r.w, "%s %s  %-7s  %s\n", glyph, c.bold(first.RuleID), sevText, first.Title)
		for _, f := range g {
			line := "   " + c.dim("└─ ") + formatLocation(f)
			if f.Baselined {
				line += " " + c.dim("(baselined)")
			}
			fmt.Fprintln(r.w, line)
		}
		if first.Remediation != "" {
			fmt.Fprintln(r.w, c.dim(textutil.Indent(first.Remediation, "      ")))
		}
		fmt.Fprintln(r.w)
	}

	s := res.Summary
	total := s.Error + s.Warning + s.Info
	footer := fmt.Sprintf("%d findings  (%d errors, %d warnings, %d info)",
		total, s.Error, s.Warning, s.Info)
	if res.BaselinedCount > 0 {
		footer += fmt.Sprintf("; %d baselined", res.BaselinedCount)
	}
	fmt.Fprintln(r.w, c.bold(footer))
	if res.StaleBaselineCount > 0 {
		fmt.Fprintln(r.w, c.warn(fmt.Sprintf(
			"note: %d baseline entr%s no longer match — run `llm-lint baseline prune` to clean up",
			res.StaleBaselineCount, plural(res.StaleBaselineCount, "y", "ies"))))
	}
	return nil
}

func plural(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}

func groupByRule(fs []findings.Finding) [][]findings.Finding {
	var groups [][]findings.Finding
	current := ""
	for _, f := range fs {
		if f.RuleID != current {
			groups = append(groups, []findings.Finding{f})
			current = f.RuleID
		} else {
			groups[len(groups)-1] = append(groups[len(groups)-1], f)
		}
	}
	return groups
}

func formatLocation(f findings.Finding) string {
	if f.Location.Kind == findings.LocCommit {
		s := fmt.Sprintf("commit %s", textutil.ShortSHA(f.Location.CommitSHA))
		if f.Location.CommitMsg != "" {
			s += fmt.Sprintf(" %q", f.Location.CommitMsg)
		}
		if f.Location.Author != "" {
			s += " (" + f.Location.Author + ")"
		}
		if f.Location.Snippet != "" {
			s += "\n      " + f.Location.Snippet
		}
		return s
	}
	if f.Location.Kind == findings.LocPullRequest {
		return pullRequestLabel(f.Location) + "\n      " + f.Location.Snippet
	}
	loc := f.Location.Path
	if f.Location.Line > 0 {
		loc = fmt.Sprintf("%s:%d", loc, f.Location.Line)
	}
	if f.Location.Snippet != "" {
		loc += "\n      " + f.Location.Snippet
	}
	return loc
}

// pullRequestLabel names the place of a pull request finding, for example
// "PR #50 description:12".
func pullRequestLabel(loc findings.Location) string {
	s := fmt.Sprintf("PR #%d %s", loc.PRNumber, loc.PRField)
	if loc.Line > 0 {
		s += fmt.Sprintf(":%d", loc.Line)
	}
	return s
}

func severityGlyph(sev rules.Severity, c colors) (string, string) {
	switch sev {
	case rules.SevError:
		return c.err("✗"), c.err("error")
	case rules.SevWarning:
		return c.warn("⚠"), c.warn("warning")
	case rules.SevInfo:
		return c.info("ℹ"), c.info("info")
	}
	return "?", string(sev)
}

type sprintFn func(a ...interface{}) string

type colors struct {
	bold sprintFn
	dim  sprintFn
	err  sprintFn
	warn sprintFn
	info sprintFn
	ok   sprintFn
}

func newColors(enabled bool) colors {
	if !enabled {
		id := sprintFn(func(a ...interface{}) string {
			return fmt.Sprint(a...)
		})
		return colors{bold: id, dim: id, err: id, warn: id, info: id, ok: id}
	}
	return colors{
		bold: color.New(color.Bold).SprintFunc(),
		dim:  color.New(color.Faint).SprintFunc(),
		err:  color.New(color.FgRed, color.Bold).SprintFunc(),
		warn: color.New(color.FgYellow).SprintFunc(),
		info: color.New(color.FgCyan).SprintFunc(),
		ok:   color.New(color.FgGreen, color.Bold).SprintFunc(),
	}
}
