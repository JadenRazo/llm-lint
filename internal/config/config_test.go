package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/JadenRazo/llm-lint/internal/config"
	"github.com/JadenRazo/llm-lint/internal/rules"

	_ "github.com/JadenRazo/llm-lint/internal/rules/builtin"
)

func TestLoad_DefaultsWhenNoFile(t *testing.T) {
	dir := t.TempDir()
	cfg, err := config.Load(".llmlint.yaml", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.GitEnabled() {
		t.Error("git scan should default to enabled")
	}
	if !cfg.FilesystemEnabled() {
		t.Error("fs scan should default to enabled")
	}
	if cfg.HistoryDepth() != 1000 {
		t.Errorf("history depth default: got %d want 1000", cfg.HistoryDepth())
	}
	if cfg.FailOn != rules.SevError {
		t.Errorf("fail_on default should be error, got %q", cfg.FailOn)
	}
}

func TestLoad_ParsesFile(t *testing.T) {
	dir := t.TempDir()
	yaml := `version: 1
ignore:
  - "vendor/**"
  - "testdata/**"
rules:
  LLM004:
    enabled: false
  LLM013:
    severity: warning
fail_on: warning
scan:
  git_history_depth: 50
fix:
  git_history: scanned
`
	if err := os.WriteFile(filepath.Join(dir, ".llmlint.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(".llmlint.yaml", dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IsRuleEnabled("LLM004") {
		t.Error("LLM004 should be disabled")
	}
	if !cfg.IsRuleEnabled("LLM001") {
		t.Error("LLM001 should still be enabled")
	}
	if got := cfg.EffectiveSeverity("LLM013", rules.SevInfo); got != rules.SevWarning {
		t.Errorf("LLM013 severity override: got %s want warning", got)
	}
	if !cfg.IsIgnored("vendor/foo/bar.go") {
		t.Error("vendor/foo/bar.go should be ignored")
	}
	if cfg.IsIgnored("src/main.go") {
		t.Error("src/main.go should not be ignored")
	}
	if cfg.HistoryDepth() != 50 {
		t.Errorf("depth: got %d want 50", cfg.HistoryDepth())
	}
	if cfg.FixGitHistory() != "scanned" {
		t.Errorf("fix.git_history: got %q want scanned", cfg.FixGitHistory())
	}
}

func TestApplyCLIOverrides_NoGit(t *testing.T) {
	cfg, err := config.Load(".llmlint.yaml", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ApplyCLIOverrides(config.CLIOverrides{NoGit: true}); err != nil {
		t.Fatal(err)
	}
	if cfg.GitEnabled() {
		t.Error("--no-git should disable git")
	}
}

func TestApplyCLIOverrides_IncludeExclude(t *testing.T) {
	cfg, err := config.Load(".llmlint.yaml", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ApplyCLIOverrides(config.CLIOverrides{
		Includes: []string{"LLM002"},
		Excludes: []string{"LLM001"},
	}); err != nil {
		t.Fatal(err)
	}
	if cfg.IsRuleEnabled("LLM001") {
		t.Error("LLM001 should be excluded")
	}
	if !cfg.IsRuleEnabled("LLM002") {
		t.Error("LLM002 should be force-included")
	}
}

func TestApplyCLIOverrides_UnknownRuleIDs(t *testing.T) {
	cfg, err := config.Load(".llmlint.yaml", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ApplyCLIOverrides(config.CLIOverrides{Includes: []string{"LLM099"}}); err == nil {
		t.Error("unknown rule id in --include should error")
	}
	if err := cfg.ApplyCLIOverrides(config.CLIOverrides{Excludes: []string{"NOPE"}}); err == nil {
		t.Error("unknown rule id in --exclude should error")
	}
}

func TestApplyCLIOverrides_BaselineFlags(t *testing.T) {
	cfg, err := config.Load(".llmlint.yaml", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.BaselineEnabled() {
		t.Error("baseline should default to enabled")
	}
	if cfg.BaselinePath() != "" {
		t.Errorf("default BaselinePath should be empty; got %q", cfg.BaselinePath())
	}
	if cfg.BaselineStaleAction() != "warn" {
		t.Errorf("default stale_action should be warn; got %q", cfg.BaselineStaleAction())
	}
	if !cfg.BaselineIncludeSnippets() {
		t.Error("include_snippets should default to true")
	}
	if cfg.Since() != "" || cfg.StagedOnly() {
		t.Error("Since/StagedOnly should default to zero")
	}
	if cfg.FixGitHistory() != "latest" {
		t.Errorf("FixGitHistory default: got %q want latest", cfg.FixGitHistory())
	}

	if err := cfg.ApplyCLIOverrides(config.CLIOverrides{
		Since:             "HEAD~5",
		BaselinePath:      "custom-baseline.yaml",
		NoBaseline:        true,
		BaselineStaleFail: true,
		FixGitHistory:     "none",
	}); err != nil {
		t.Fatal(err)
	}
	if cfg.Since() != "HEAD~5" {
		t.Errorf("Since: got %q want HEAD~5", cfg.Since())
	}
	if cfg.BaselineEnabled() {
		t.Error("--no-baseline should disable baseline")
	}
	if cfg.BaselinePath() != "custom-baseline.yaml" {
		t.Errorf("BaselinePath: got %q want custom-baseline.yaml", cfg.BaselinePath())
	}
	if cfg.BaselineStaleAction() != "fail" {
		t.Errorf("--baseline-stale-fail should override stale_action to 'fail'; got %q", cfg.BaselineStaleAction())
	}
	if cfg.FixGitHistory() != "none" {
		t.Errorf("FixGitHistory override: got %q want none", cfg.FixGitHistory())
	}
}

func TestApplyCLIOverrides_StagedOnlyAndSinceMutex(t *testing.T) {
	cfg, err := config.Load(".llmlint.yaml", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	err = cfg.ApplyCLIOverrides(config.CLIOverrides{StagedOnly: true, Since: "HEAD~1"})
	if err == nil {
		t.Error("expected error when --staged-only and --since are both set")
	}
}

func TestApplyCLIOverrides_StagedOnly(t *testing.T) {
	cfg, err := config.Load(".llmlint.yaml", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ApplyCLIOverrides(config.CLIOverrides{StagedOnly: true}); err != nil {
		t.Fatal(err)
	}
	if !cfg.StagedOnly() {
		t.Error("StagedOnly should be true after CLI override")
	}
}

func TestBaselineConfig_FileOverridesAndIncludeSnippetsFalse(t *testing.T) {
	dir := t.TempDir()
	yaml := `version: 1
baseline:
  path: custom/path.yaml
  stale_action: ignore
  include_snippets: false
`
	if err := os.WriteFile(filepath.Join(dir, ".llmlint.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(".llmlint.yaml", dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaselinePath() != "custom/path.yaml" {
		t.Errorf("BaselinePath: got %q want custom/path.yaml", cfg.BaselinePath())
	}
	if cfg.BaselineStaleAction() != "ignore" {
		t.Errorf("stale_action: got %q want ignore", cfg.BaselineStaleAction())
	}
	if cfg.BaselineIncludeSnippets() {
		t.Error("include_snippets=false should disable snippets")
	}
}

func TestLoad_RejectsInvalidStaleAction(t *testing.T) {
	dir := t.TempDir()
	yaml := `version: 1
baseline:
  stale_action: explode
`
	if err := os.WriteFile(filepath.Join(dir, ".llmlint.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(".llmlint.yaml", dir); err == nil {
		t.Error("expected error for invalid stale_action; got nil")
	}
}

func TestLoad_RejectsInvalidFixGitHistory(t *testing.T) {
	dir := t.TempDir()
	yaml := `version: 1
fix:
  git_history: everything
`
	if err := os.WriteFile(filepath.Join(dir, ".llmlint.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(".llmlint.yaml", dir); err == nil {
		t.Error("expected error for invalid fix.git_history; got nil")
	}
}

func TestCategoriesFilter(t *testing.T) {
	dir := t.TempDir()
	yaml := `version: 1
categories:
  - claude
`
	if err := os.WriteFile(filepath.Join(dir, ".llmlint.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(".llmlint.yaml", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.IsRuleEnabled("LLM001") {
		t.Error("claude category rule should be enabled")
	}
	if cfg.IsRuleEnabled("LLM006") {
		t.Error("cursor category rule should be filtered out when only claude is in categories")
	}
}

func writeCfg(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".llmlint.yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoad_StrictValidation(t *testing.T) {
	cases := []struct {
		name string
		yaml string
	}{
		{"unknown top-level key", "ignroe:\n  - vendor/**\n"},
		{"unknown rule id", "rules:\n  LLM099:\n    enabled: false\n"},
		{"unknown category", "categories:\n  - claud\n"},
		{"invalid rule severity", "rules:\n  LLM001:\n    severity: critical\n"},
		{"invalid fail_on", "fail_on: fatal\n"},
		{"unsupported version", "version: 99\n"},
		{"invalid ignore glob", "ignore:\n  - \"a[\"\n"},
		{"negative history depth", "scan:\n  git_history_depth: -1\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeCfg(t, tc.yaml)
			if _, err := config.Load(".llmlint.yaml", dir); err == nil {
				t.Errorf("config %q should be rejected", tc.yaml)
			}
		})
	}
}

func TestLoad_HistoryDepth(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want int
	}{
		{"explicit zero means full history", "scan:\n  git_history_depth: 0\n", 0},
		{"explicit limit", "scan:\n  git_history_depth: 50\n", 50},
		{"scan block without the key keeps the default", "scan:\n  git_history: true\n", 1000},
		{"no scan block keeps the default", "version: 1\n", 1000},
		{"empty scan block keeps the default", "scan:\n", 1000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := config.Load(".llmlint.yaml", writeCfg(t, tc.yaml))
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.HistoryDepth(); got != tc.want {
				t.Errorf("HistoryDepth() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestLoad_ValidConfigStillLoads(t *testing.T) {
	dir := writeCfg(t, "version: 1\ncategories:\n  - claude\nrules:\n  LLM001:\n    severity: warning\nfail_on: warning\nignore:\n  - vendor/**\n")
	cfg, err := config.Load(".llmlint.yaml", dir)
	if err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if got := cfg.EffectiveSeverity("LLM001", rules.SevError); got != rules.SevWarning {
		t.Errorf("severity override not applied: %v", got)
	}
}

func TestIsIgnoredDir_PrunesGlobSuffixPatterns(t *testing.T) {
	cfg, err := config.Load(".llmlint.yaml", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Defaults include vendor/** and node_modules/**; the directories
	// themselves must be prunable, not just their contents.
	for _, dir := range []string{"vendor", "node_modules"} {
		if !cfg.IsIgnoredDir(dir) {
			t.Errorf("IsIgnoredDir(%q) = false, want true", dir)
		}
	}
	// "node_modules/**" covers only the top-level directory; a nested one
	// was never ignored by the file filter, so it must not be pruned.
	for _, dir := range []string{"src", "sub/node_modules"} {
		if cfg.IsIgnoredDir(dir) {
			t.Errorf("IsIgnoredDir(%q) = true, want false", dir)
		}
	}
}
