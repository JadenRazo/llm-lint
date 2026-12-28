package builtin

// Patterns shared by the rules that recognize an agent by name or address.
//
// People are called Claude, Devin, Cody and Trae, and vendors employ people, so
// neither a bare first name nor a vendor's domain identifies an agent. The
// patterns use the addresses that tools commit with, the accounts of GitHub
// apps, and names no person has.
const (
	// claudeAddress matches the addresses that Claude tools commit with.
	claudeAddress = `(?:\bnoreply@anthropic\.com\b|\bclaude\[bot\]@users\.noreply\.github\.com\b)`

	// claudeModel matches Claude followed by a model or product name.
	claudeModel = `claude(?:[ -](?:code|opus|sonnet|haiku|fable)\b)`

	// agentAddress matches the addresses of other coding agents.
	agentAddress = `(?:` +
		`\bcursoragent@cursor\.com\b` +
		`|\b(?:noreply|codex)@openai\.com\b` +
		`|\bcopilot@(?:github\.com|users\.noreply\.github\.com)\b` +
		`|\b(?:openhands|opendevin)@all-hands\.dev\b` +
		`|\bnoreply@opencode\.ai\b|\bopencode@sst\.dev\b` +
		`|\bcrush@charm\.land\b` +
		`|\b(?:oz-)?agent@warp\.dev\b` +
		`|\bqwen-coder ?@alibabacloud\.com\b|\bnoreply@qwen\.ai\b` +
		`|\b(?:noreply|aider)@aider\.chat\b` +
		`|\broomote@roocode\.com\b` +
		`|\bamp@ampcode\.com\b` +
		`|\bvibe@mistral\.ai\b` +
		`|\bnoreply@coderabbit\.ai\b` +
		`|\b(?:noreply|codeium|windsurf|cascade)@(?:codeium|windsurf)\.com\b` +
		`|\b` + agentApp + `\[bot\]@users\.noreply\.github\.com\b` +
		`)`

	// agentApp matches the GitHub app name of a coding agent, without "[bot]".
	agentApp = `(?:copilot-swe-agent|cursor|chatgpt-codex-connector|gemini-code-assist|gemini-cli` +
		`|google-labs-jules|devin-ai-integration|opencode-agent|factory-droid|roomote|qwen-code` +
		`|coderabbitai|ellipsis-dev|greptile-apps|cubic-dev-ai|sweep-ai|codegen-sh` +
		`|gpt-engineer-app|lovable-dev|v0|amazon-q-developer|kiro-agent|jetbrains-junie)`

	// agentName matches names that only a tool commits under. Use it where the
	// name is followed by an address or a model.
	agentName = `(?:(?:github )?copilot(?: app| autofix[^<]*)?|(?:openai )?codex(?: cli)?|cursor agent|chatgpt` +
		`|gemini(?: cli| code assist)|qwen[- ]coder|opencode|aider|roo code)`

	// toolName matches tools as they name themselves in a footer or an
	// attribution trailer. Claude has rules of its own.
	toolName = `(?:(?:openai )?codex|chatgpt|gpt-\d|cursor|(?:github )?copilot|gemini|(?:google )?jules|devin|amp` +
		`|openhands|opencode|(?:charm )?crush|(?:factory )?droid|replit|lovable|warp|oz|kiro|qwen|aider` +
		`|roo code|junie|augment|windsurf|cascade|v0|goose|cline|grok|trae|amazon q|kilo code|qoder|deepseek|kimi)`

	// markup matches what can surround a footer: Markdown, emoji, HTML tags.
	markup = `(?:<[^>\n]*>|[^\p{L}\p{N}\n])*`

	// thisChange matches the optional start of a footer that is a sentence.
	thisChange = `(?:this (?:pr|pull request|commit|change) (?:was|is) )?`

	// agentBranch matches the branch prefixes that agents use by default.
	agentBranch = `(?:claude|codex|cursor|copilot|devin|jules|opencode|openhands)/`

	// chatLink matches the address of a conversation or an agent run. Such a
	// link is private to an account, or publishes the conversation.
	chatLink = `(?:` +
		`\bclaude\.ai/(?:code/session_|share/|chat/)[\w-]+` +
		`|\bchatgpt\.com/(?:share/|c/|codex/(?:cloud/)?tasks/)[\w-]+` +
		`|\bchat\.openai\.com/(?:share|c)/[\w-]+` +
		`|\bcursor\.com/(?:background-agent\?bcid=|agents/bc-|agents\?id=bc-)` +
		`|\bapp\.devin\.ai/sessions/\w+` +
		`|\bjules\.google\.com/(?:task|session)/\w+` +
		`|\bampcode\.com/threads/t-` +
		`|\bapp\.warp\.dev/conversation/` +
		`|\bgemini\.google\.com/share/\w+|\bg\.co/gemini/share/\w+` +
		`|\bgrok\.com/share/` +
		`)`
)
