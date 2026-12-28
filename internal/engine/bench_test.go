package engine_test

import (
	"os"
	"testing"

	"github.com/JadenRazo/llm-lint/internal/config"
	"github.com/JadenRazo/llm-lint/internal/engine"
	"github.com/JadenRazo/llm-lint/internal/rules"
	_ "github.com/JadenRazo/llm-lint/internal/rules/builtin"
)

// BenchmarkScanRepo scans the checkout named by LLMLINT_BENCH_REPO.
func BenchmarkScanRepo(b *testing.B) {
	root := os.Getenv("LLMLINT_BENCH_REPO")
	if root == "" {
		b.Skip("set LLMLINT_BENCH_REPO to a checkout to benchmark")
	}
	for _, mode := range []struct {
		name  string
		noGit bool
	}{{"files", true}, {"files+history", false}} {
		b.Run(mode.name, func(b *testing.B) {
			for b.Loop() {
				cfg, err := config.Load("", root)
				if err != nil {
					b.Fatal(err)
				}
				if err := cfg.ApplyCLIOverrides(config.CLIOverrides{NoGit: mode.noGit, NoBaseline: true}); err != nil {
					b.Fatal(err)
				}
				if _, err := engine.New(rules.DefaultRegistry(), cfg).Run(root); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
