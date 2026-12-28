package builtin_test

import (
	"sort"
	"strings"
	"testing"

	"github.com/JadenRazo/llm-lint/internal/match"
	"github.com/JadenRazo/llm-lint/internal/rules"

	_ "github.com/JadenRazo/llm-lint/internal/rules/builtin"
)

func patternsOf(r rules.Rule) []string {
	for _, p := range [][]string{r.ContentPatterns, r.TrailerPatterns, r.MessagePatterns, r.IdentityPatterns} {
		if len(p) > 0 {
			return p
		}
	}
	return nil
}

// matching returns the IDs of the rules of the given kinds that match text.
func matching(t *testing.T, text string, kinds ...rules.Kind) string {
	t.Helper()
	var ids []string
	for _, r := range rules.All() {
		for _, k := range kinds {
			if r.Kind != k {
				continue
			}
			l, err := match.NewLines([][]string{patternsOf(r)})
			if err != nil {
				t.Fatalf("%s: %v", r.ID, err)
			}
			if len(l.Find([]byte(text))) > 0 {
				ids = append(ids, r.ID)
			}
		}
	}
	sort.Strings(ids)
	return strings.Join(ids, " ")
}

// A pattern without a literal runs on every line of every file, which is what
// made scans slow before. Give it a fixed word of three or more characters.
func TestEveryPatternHasARequiredLiteral(t *testing.T) {
	for _, r := range rules.All() {
		l, err := match.NewLines([][]string{patternsOf(r)})
		if err != nil {
			t.Fatalf("%s: %v", r.ID, err)
		}
		if slow := l.Unfiltered(); len(slow) > 0 {
			t.Errorf("%s: patterns that have to run on every line: %q", r.ID, slow)
		}
	}
}

// The trailers and footers are copied from public commits. The people are made
// up, on the pattern of real ones that earlier rules reported.
func TestCommitMessagePatterns(t *testing.T) {
	for text, want := range map[string]string{
		"Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>":                                            "LLM003",
		"Co-Authored-By: Claude Sonnet 4.6 noreply@anthropic.com":                                                         "LLM003",
		"Co-authored-by: claude[bot] <209825114+claude[bot]@users.noreply.github.com>":                                    "LLM003",
		"Co-authored-by: Claude Code":                                                                                     "LLM003",
		"Co-authored-by: Cursor Agent <cursoragent@cursor.com>":                                                           "LLM012",
		"Co-authored-by: Copilot App <223556219+Copilot@users.noreply.github.com>":                                        "LLM012",
		"Co-authored-by: Copilot Autofix powered by AI <62310815+github-advanced-security[bot]@users.noreply.github.com>": "LLM012",
		"Co-authored-by: copilot-swe-agent[bot] <198982749+Copilot@users.noreply.github.com>":                             "LLM012",
		"Co-Authored-By: Codex (gpt-6-astra) <noreply@openai.com>":                                                        "LLM012",
		"Co-authored-by: Codex <199175422+chatgpt-codex-connector[bot]@users.noreply.github.com>":                         "LLM012",
		"Co-authored-by: gemini-code-assist[bot] <176961590+gemini-code-assist[bot]@users.noreply.github.com>":            "LLM012",
		"Co-authored-by: google-labs-jules[bot] <161369871+google-labs-jules[bot]@users.noreply.github.com>":              "LLM012",
		"Co-authored-by: Devin AI <158243242+devin-ai-integration[bot]@users.noreply.github.com>":                         "LLM012",
		"Co-authored-by: openhands <openhands@all-hands.dev>":                                                             "LLM012",
		"Co-Authored-By: OpenCode <noreply@opencode.ai>":                                                                  "LLM012",
		"Co-authored-by: Qwen-Coder <qwen-coder@alibabacloud.com>":                                                        "LLM012",
		"Co-Authored-By: Crush <crush@charm.land>":                                                                        "LLM012",
		"Co-Authored-By: Oz <oz-agent@warp.dev>":                                                                          "LLM012",
		"Co-authored-by: Roo Code <roomote@roocode.com>":                                                                  "LLM012",
		"Co-authored-by: Amp <amp@ampcode.com>":                                                                           "LLM012",
		"Co-authored-by: aider (openai/gpt-5) <aider@aider.chat>":                                                         "LLM012",
		"Co-authored-by: coderabbitai[bot] <136622811+coderabbitai[bot]@users.noreply.github.com>":                        "LLM012",
		"Assisted-by: Crush:claude-opus-5-5":                                                                              "LLM020",
		"Assisted-by: Claude Opus 5 (Claude Code)":                                                                        "LLM020",
		"Assisted-by: GLM-4.7 via Crush <crush@charm.land>":                                                               "LLM020",
		"Made-with: Cursor": "LLM020",
		"Copilot-Session: 0f8fad5b-d9cb-469f-a165-70867728950e":                                                     "LLM021",
		"Amp-Thread-ID: https://ampcode.com/threads/T-0f8fad5b-d9cb-469f-a165-70867728950e":                         "LLM021 LLM023",
		"Replit-Commit-Author: Agent":                                                                               "LLM021",
		"X-Lovable-Edit-ID: edt-0f8fad5b":                                                                           "LLM021",
		"🤖 Generated with [Claude Code](https://claude.com/claude-code)":                                            "LLM004",
		"Generated by [Claude Code](https://claude.ai/code)":                                                        "LLM004",
		"🤖 Generated with [Qwen Code](https://github.com/QwenLM/qwen-code)":                                         "LLM022",
		"💘 Generated with Crush":                                                                                    "LLM022",
		"_This PR was generated with [Oz](https://warp.dev/oz)._":                                                   "LLM022",
		"Made with [Cursor](https://cursor.com)":                                                                    "LLM022",
		"Generated with AI":                                                                                         "LLM022",
		"<sub>Generated by Codex</sub>":                                                                             "LLM022",
		"<!-- Generated by [Copilot](https://github.com/copilot) -->":                                               "LLM022",
		"🤖 Generated with Warp Agent Mode":                                                                          "LLM022",
		"_Generated by [Claude Code](https://claude.ai/code)_":                                                      "LLM004",
		"<sub>Generated by Claude Code</sub>":                                                                       "LLM004",
		"🤖 Generated with [Qoder][https://qoder.com]":                                                               "LLM022",
		"_This PR was created by [Oz](https://warp.dev/oz) (running Codex)._":                                       "LLM022",
		"_This PR was created by [Warp](https://warp.dev) (running":                                                 "LLM022",
		"Co-Authored-By: Oz &lt;oz-agent@warp.dev&gt;":                                                              "LLM012",
		"Co-authored-by: Claude   Code":                                                                             "LLM003",
		"Co-authored-by: Claude 3.5 Sonnet <claude-3-5-sonnet@anthropic.com>":                                       "LLM003",
		"Co-authored-by: GitHub Copilot Chat":                                                                       "LLM012",
		"Assisted-by: Claude (Anthropic) / claude-opus-5":                                                           "LLM020",
		"Assisted-by: OpenAI Codex":                                                                                 "LLM020",
		"Assisted-by: Kimi K2.5 via Crush":                                                                          "LLM020",
		"Assisted-by: GPT-4o":                                                                                       "LLM020",
		"Assisted-by: GitHub Copilot Chat":                                                                          "LLM020",
		"Assisted-by: Claude Code (Opus) via thread-watch":                                                          "LLM020",
		"Assisted-by: AWS Claude Opus 4.6":                                                                          "LLM020",
		"Co-authored-by: Claude-3.5-Sonnet <claude-3-5-sonnet@anthropic.com>":                                       "LLM003",
		"Co-authored-by: Claude (Opus 5) <claude@anthropic.com>":                                                    "LLM003",
		"Co-authored-by: Claude <claude-opus-4-7@anthropic.com>":                                                    "LLM003",
		"Co-authored-by: Codex Using gpt-5.6-sol":                                                                   "LLM012",
		"*PR created automatically by Jules for task [123](https://jules.google.com/task/123) started by @someone*": "LLM022 LLM023",
		"Generated by [Devin](https://devin.ai)":                                                                    "LLM022",
		"Generated-by: Claude":                                                                                      "LLM020",
		"Link to Devin run: https://app.devin.ai/sessions/0f8fad5bd9cb469f":                                         "LLM023",
		"[Codex Task](https://chatgpt.com/codex/tasks/task_e_68)":                                                   "LLM023",
		"Merge pull request #101 from someone/codex/app-improvements":                                               "LLM025",
		"Merge branch 'claude/fix-login' into main":                                                                 "LLM025",
		"Merge remote-tracking branch 'origin/cursor/fix-login' into fix":                                           "LLM025",

		// People, some of whom work for the vendors.
		"Co-authored-by: Claude Dupont <claude@example.com>":                                  "",
		"Co-authored-by: Erin Example <erin@openai.com>":                                      "",
		"Co-authored-by: Quinn Example <quinn@anthropic.com>":                                 "",
		"Co-authored-by: Andy Example <andy@warp.dev>":                                        "",
		"Co-authored-by: Paul Example <paul@aider.chat>":                                      "",
		"Co-authored-by: Devin Example <devin@example.com>":                                   "",
		"Co-authored-by: Cody Example <1234+cody@users.noreply.github.com>":                   "",
		"Co-authored-by: Adam <1234+adamdotdevin@users.noreply.github.com>":                   "",
		"Signed-off-by: dependabot[bot] <support@github.com>":                                 "",
		"Co-authored-by: dependabot[bot] <49699333+dependabot[bot]@users.noreply.github.com>": "",
		"Co-authored-by: Claude Dupont <claude@anthropic.com>":                                "",
		"Co-authored-by: Sam <1234+sam-copilot@users.noreply.github.com>":                     "",
		"Co-authored-by: Claude (Platform) <claude@anthropic.com>":                            "",
		"Signed-off-by: Sam <codex@openai.com.example.org>":                                   "",
		"Co-developed-by: Junie <junie@example.org>":                                          "",
		"Assisted-by: Devin Smith (Claude Code integration) <devin@example.org>":              "",
		"Assisted-by: Devin Smith <devin@example.org>":                                        "",
		"Assisted-by: Jules":                             "",
		"Co-developed-by: Jules Martin <jm@example.com>": "",
		"Signed-off-by: Sam <sam+codex@openai.com>":      "",
		"Reviewed-by: Trae Example <trae@example.com>":   "",

		// Sentences about tools.
		"Fix files generated by Codex CLI":                                      "",
		"Fix docs generated by Claude":                                          "",
		"generated by Claude Code runs last week.":                              "",
		"generated by Codex runs last week.":                                    "",
		"Generated with Crush line, including validation.":                      "",
		"Generated by [Cursor](https://cursor.com) is a label we removed.":      "",
		"PR created automatically by Jules was reverted due to a regression.":   "",
		"Generated by [Devin Smith](https://example.org/smith)":                 "",
		"https://example.org//chatgpt.com/share/x":                              "",
		"See https://example.org/chatgpt.com/share/help for more.":              "",
		"feat: add a Gemini provider":                                           "",
		"Made with care by the Cursor team":                                     "",
		"Generated-by: protoc-gen-go v1.36":                                     "",
		"Merge pull request #7 from claude/patch-1":                             "",
		"Merge branch 'feature/copilot-support' into main":                      "",
		"See https://cursor.com/docs and https://chatgpt.com/codex for details": "",
	} {
		if got := matching(t, text, rules.KindGitTrailer, rules.KindGitMessage); got != want {
			t.Errorf("%s\n got %q want %q", text, got, want)
		}
	}
}

func TestIdentityPatterns(t *testing.T) {
	for text, want := range map[string]string{
		"Claude <noreply@anthropic.com>":                                              "LLM024",
		"claude[bot] <41898282+claude[bot]@users.noreply.github.com>":                 "LLM024",
		"Cursor Agent <cursoragent@cursor.com>":                                       "LLM024",
		"copilot-swe-agent[bot] <198982749+Copilot@users.noreply.github.com>":         "LLM024",
		"opencode-agent[bot] <opencode-agent[bot]@users.noreply.github.com>":          "LLM024",
		"roomote-v0[bot] <219738659+roomote-v0[bot]@users.noreply.github.com>":        "LLM024",
		"Sam <sam+codex@openai.com>":                                                  "",
		"Ann Example (aider) <ann@example.com>":                                       "LLM024",
		"Claude Dupont <claude@example.com>":                                          "",
		"Erin Example <erin@openai.com>":                                              "",
		"github-actions[bot] <41898282+github-actions[bot]@users.noreply.github.com>": "",
		"GitHub <noreply@github.com>":                                                 "",
		"Aider Example <aider.example@example.com>":                                   "",
	} {
		if got := matching(t, text, rules.KindGitIdentity); got != want {
			t.Errorf("%s: got %q want %q", text, got, want)
		}
	}
}

func TestContentPatterns(t *testing.T) {
	for text, want := range map[string]string{
		"I’m sorry, but I can’t help with that.":                                "LLM013",
		"As of my last knowledge update, the API returns JSON.":                 "LLM013",
		"Certainly! Here's the updated component:":                              "LLM013",
		"# Generated by ChatGPT":                                                "LLM014",
		"<!-- This page was generated with Gemini -->":                          "LLM014",
		"  Co-Authored-By: Claude <noreply@anthropic.com>":                      "LLM014",
		"The limit is 100 :contentReference[oaicite:3]{index=3}.":               "LLM026",
		"as reported citeturn0search4 last year":                                "LLM026",
		"The limit is 100【12†source】.":                                          "LLM026",
		"[docs](https://example.com/a?utm_source=chatgpt.com)":                  "LLM026",
		"[Download](sandbox:/mnt/data/report.csv)":                              "LLM026",
		"[cite_start]The river rose.[cite: 4, 12]":                              "LLM026",
		"// see https://chatgpt.com/share/0f8fad5b-d9cb-469f-a165-70867728950e": "LLM026",

		`label = "Generated by Gemini"`:                       "",
		"Docs generated with codex are reviewed by a person.": "",
		"rows generated by cursor iteration":                  "",
		"// Code generated by protoc-gen-go. DO NOT EDIT.":    "",
		"I'm sorry to say that the build failed.":             "",
		"https://example.com/?utm_source=newsletter":          "",
		"\\cite{smith} [citation needed] [cite]":              "",
		"see turn1 and search0":                               "",
		"https://chatgpt.com/codex":                           "",
	} {
		if got := matching(t, text, rules.KindContent); got != want {
			t.Errorf("%s: got %q want %q", text, got, want)
		}
	}
}
