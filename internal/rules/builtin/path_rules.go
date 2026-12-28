package builtin

import "github.com/JadenRazo/llm-lint/internal/rules"

func init() {
	rules.Register(rules.Rule{
		ID:       "LLM001",
		Title:    "CLAUDE.md committed",
		Severity: rules.SevError,
		Category: rules.CatClaude,
		Kind:     rules.KindPath,
		PathGlobs: []string{
			"CLAUDE.md",
			"**/CLAUDE.md",
			"Claude.md",
			"**/Claude.md",
			"claude.md",
			"**/claude.md",
		},
		AutoFix:     rules.AutoFix{GitignorePatterns: []string{"CLAUDE.md"}},
		Description: "CLAUDE.md is read by Claude Code as repo-specific context. It should not ship to production codebases.",
		Remediation: `Add CLAUDE.md to .gitignore, then untrack it:

    echo 'CLAUDE.md' >> .gitignore
    git rm --cached CLAUDE.md
    git commit -m "chore: untrack CLAUDE.md"

If you want repo guidance for Claude Code, keep a local-only file at
.claude/CLAUDE.md and add .claude/ to .gitignore.`,
	})

	rules.Register(rules.Rule{
		ID:       "LLM002",
		Title:    ".claude/ directory tracked",
		Severity: rules.SevError,
		Category: rules.CatClaude,
		Kind:     rules.KindPath,
		PathGlobs: []string{
			".claude/**",
			"**/.claude/**",
		},
		AutoFix:     rules.AutoFix{GitignorePatterns: []string{".claude/"}},
		Description: "The .claude/ directory contains local Claude Code state, settings, and slash commands; it should not be committed.",
		Remediation: `Add .claude/ to .gitignore and untrack:

    echo '.claude/' >> .gitignore
    git rm -r --cached .claude/
    git commit -m "chore: untrack .claude/"`,
	})

	rules.Register(rules.Rule{
		ID:       "LLM005",
		Title:    "Claude scratchpad / notes file",
		Severity: rules.SevWarning,
		Category: rules.CatClaude,
		Kind:     rules.KindPath,
		PathGlobs: []string{
			"CLAUDE_NOTES.md",
			"**/CLAUDE_NOTES.md",
			"CLAUDE_*.md",
			"**/CLAUDE_*.md",
			".claude.local.md",
			"**/.claude.local.md",
			"**/CLAUDE.local.md",
		},
		AutoFix:     rules.AutoFix{GitignorePatterns: []string{"CLAUDE_*.md", ".claude.local.md", "CLAUDE.local.md"}},
		Description: "Claude scratchpad/notes files are local working memory and should not ship to production.",
		Remediation: "Add the file (or pattern `CLAUDE_*.md`) to .gitignore and `git rm --cached` it.",
	})

	rules.Register(rules.Rule{
		ID:       "LLM006",
		Title:    ".cursorrules / .cursor/ tracked",
		Severity: rules.SevError,
		Category: rules.CatCursor,
		Kind:     rules.KindPath,
		PathGlobs: []string{
			".cursorrules",
			"**/.cursorrules",
			".cursor/**",
			"**/.cursor/**",
			".cursorignore",
			"**/.cursorignore",
			"**/.cursorindexingignore",
		},
		AutoFix:     rules.AutoFix{GitignorePatterns: []string{".cursorrules", ".cursor/", ".cursorignore", ".cursorindexingignore"}},
		Description: "Cursor editor rules are developer-environment specific and shouldn't ship in production repos.",
		Remediation: "Add `.cursorrules`, `.cursor/`, and `.cursorignore` to .gitignore; `git rm --cached` the existing entries.",
	})

	rules.Register(rules.Rule{
		ID:       "LLM007",
		Title:    "GitHub Copilot config tracked",
		Severity: rules.SevWarning,
		Category: rules.CatCopilot,
		Kind:     rules.KindPath,
		PathGlobs: []string{
			".github/copilot-instructions.md",
			"**/.github/copilot-instructions.md",
			".copilotignore",
			"**/.copilotignore",
			".github/copilot/**",
			"**/.github/copilot/**",
			"**/.github/instructions/**/*.instructions.md",
			"**/.github/prompts/**/*.prompt.md",
			"**/.github/chatmodes/**/*.chatmode.md",
			"**/.github/agents/**/*.agent.md",
		},
		AutoFix: rules.AutoFix{GitignorePatterns: []string{
			".github/copilot-instructions.md", ".copilotignore", ".github/copilot/",
			"**/.github/instructions/**/*.instructions.md", "**/.github/prompts/**/*.prompt.md",
			"**/.github/chatmodes/**/*.chatmode.md", "**/.github/agents/**/*.agent.md",
		}},
		Description: "Copilot configuration is editor/agent guidance and is best kept out of production repos unless your team has explicitly opted in.",
		Remediation: "If unintentional, add the path to .gitignore and `git rm --cached`. If intentional (team-shared Copilot guidance), add the rule ID to your `.llmlint.yaml` exclude list.",
	})

	rules.Register(rules.Rule{
		ID:       "LLM008",
		Title:    "Aider artifacts tracked",
		Severity: rules.SevWarning,
		Category: rules.CatAider,
		Kind:     rules.KindPath,
		PathGlobs: []string{
			".aider*",
			"**/.aider*",
		},
		AutoFix:     rules.AutoFix{GitignorePatterns: []string{".aider*"}},
		Description: "Aider config/history files (.aider.conf.yml, .aider.chat.history.md, .aider.input.history) are local AI session state.",
		Remediation: "Add `.aider*` to .gitignore and `git rm --cached`.",
	})

	rules.Register(rules.Rule{
		ID:       "LLM009",
		Title:    "Continue config tracked",
		Severity: rules.SevWarning,
		Category: rules.CatContinue,
		Kind:     rules.KindPath,
		PathGlobs: []string{
			".continue/**",
			"**/.continue/**",
			".continuerc.json",
			"**/.continuerc.json",
		},
		AutoFix:     rules.AutoFix{GitignorePatterns: []string{".continue/", ".continuerc.json"}},
		Description: "Continue (continue.dev) editor config is developer-environment specific.",
		Remediation: "Add `.continue/` and `.continuerc.json` to .gitignore.",
	})

	rules.Register(rules.Rule{
		ID:       "LLM010",
		Title:    "Codeium config tracked",
		Severity: rules.SevWarning,
		Category: rules.CatCodeium,
		Kind:     rules.KindPath,
		PathGlobs: []string{
			".codeium/**",
			"**/.codeium/**",
			"codeium.toml",
			"**/codeium.toml",
		},
		AutoFix:     rules.AutoFix{GitignorePatterns: []string{".codeium/", "codeium.toml"}},
		Description: "Codeium config / cache directory is local IDE state.",
		Remediation: "Add `.codeium/` and `codeium.toml` to .gitignore.",
	})

	rules.Register(rules.Rule{
		ID:       "LLM011",
		Title:    "Windsurf config tracked",
		Severity: rules.SevWarning,
		Category: rules.CatWindsurf,
		Kind:     rules.KindPath,
		PathGlobs: []string{
			".windsurfrules",
			"**/.windsurfrules",
			".windsurf/**",
			"**/.windsurf/**",
		},
		AutoFix:     rules.AutoFix{GitignorePatterns: []string{".windsurfrules", ".windsurf/"}},
		Description: "Windsurf editor rules and state are developer-environment specific.",
		Remediation: "Add `.windsurfrules` and `.windsurf/` to .gitignore.",
	})

	rules.Register(rules.Rule{
		ID:       "LLM015",
		Title:    "claude-code MCP referenced in .mcp.json",
		Severity: rules.SevInfo,
		Category: rules.CatClaude,
		Kind:     rules.KindPath,
		PathGlobs: []string{
			".mcp.json",
			"**/.mcp.json",
		},
		Description: "An .mcp.json at the repo root is read by Claude Code (and other MCP-aware clients). If it pins paths or local secrets, it shouldn't ship.",
		Remediation: "Review the file. If it contains local-only paths or refs (e.g. claude-code MCP servers), move it to `.claude/` (which should already be gitignored) or scrub local paths.",
	})

	rules.Register(rules.Rule{
		ID:       "LLM017",
		Title:    "Gemini CLI files tracked",
		Severity: rules.SevWarning,
		Category: rules.CatGemini,
		Kind:     rules.KindPath,
		PathGlobs: []string{
			"**/GEMINI.md",
			"**/.gemini/**",
			"**/.geminiignore",
		},
		AutoFix:     rules.AutoFix{GitignorePatterns: []string{"GEMINI.md", ".gemini/", ".geminiignore"}},
		Description: "Instructions, settings and commands for Gemini CLI and Gemini Code Assist.",
		Remediation: "Add `GEMINI.md`, `.gemini/` and `.geminiignore` to .gitignore and `git rm --cached` them. Disable LLM017 if your team shares this configuration on purpose.",
	})

	rules.Register(rules.Rule{
		ID:       "LLM018",
		Title:    "Codex files tracked",
		Severity: rules.SevWarning,
		Category: rules.CatCodex,
		Kind:     rules.KindPath,
		PathGlobs: []string{
			"**/.codex/**",
			"**/AGENTS.override.md",
		},
		AutoFix:     rules.AutoFix{GitignorePatterns: []string{".codex/", "AGENTS.override.md"}},
		Description: "Codex settings and local instruction overrides. The shared AGENTS.md is a tool-neutral format and is not reported.",
		Remediation: "Add `.codex/` and `AGENTS.override.md` to .gitignore and `git rm --cached` them.",
	})

	rules.Register(rules.Rule{
		ID:        "LLM019",
		Title:     "Files of another AI coding tool tracked",
		Severity:  rules.SevWarning,
		Category:  rules.CatGeneric,
		Kind:      rules.KindPath,
		PathGlobs: otherToolGlobs(),
		// No automatic fix: it would add the files of every tool in the list to
		// .gitignore, not only those of the one found.
		Description: "Instructions, settings or session files of Amazon Q, Augment, Cline, Crush, Factory, Goose, JetBrains AI, Junie, Kilo Code, Kiro, OpenCode, OpenHands, Qwen Code, Roo Code, SpecStory, Tabnine, Trae, Warp or Zencoder.",
		Remediation: "Add the reported file or directory to .gitignore and `git rm --cached` it. If your team shares it on purpose, add the path to `ignore` in `.llmlint.yaml`.",
	})
}

func otherToolGlobs() []string {
	var globs []string
	for _, dir := range []string{
		".aiassistant", ".amazonq", ".augment", ".cline", ".clinerules", ".crush", ".factory",
		".goose", ".junie", ".kilocode", ".kiro", ".openhands", ".opencode", ".qwen", ".roo",
		".specstory", ".tabnine", ".trae", ".warp", ".zencoder",
	} {
		// Also matches a file of this name, as with .clinerules.
		globs = append(globs, "**/"+dir+"/**")
	}
	for _, file := range []string{
		".augment-guidelines", ".augmentignore", ".clineignore", ".crush.json", ".goosehints",
		".kilocodemodes", ".rooignore", ".roomodes", ".roorules", ".roorules-*",
		".warpindexingignore", "CRUSH.md", "QWEN.md", "WARP.md", "opencode.json", "opencode.jsonc",
	} {
		globs = append(globs, "**/"+file)
	}
	return globs
}
