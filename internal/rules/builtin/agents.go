package builtin

// Patterns shared by the rules that recognize an agent by name or address.
//
// People are called Claude, Devin, Cody and Trae, and vendors employ people, so
// neither a bare first name nor a vendor's domain identifies an agent. The
// patterns use the addresses that tools commit with, the accounts of GitHub
// apps, and names no person has.
const (
	// addressStart keeps an address from matching the end of a longer one, as
	// in sam+codex@openai.com. GitHub puts the account number in front, and an
	// escaped "&lt;" ends in a semicolon.
	addressStart = `(?:^|[<\s(:;])(?:\d+\+)?`

	// addressEnd keeps openai.com from matching openai.com.example.org.
	addressEnd = `(?:$|[>\s),;&])`

	// claudeAddress matches the addresses that Claude tools commit with.
	claudeAddress = addressStart + `(?:noreply@anthropic\.com|claude\[bot\]@users\.noreply\.github\.com)` + addressEnd

	// claudeModel matches Claude followed by a model or product name.
	claudeModel = `claude(?:\s+|-)(?:code|opus|sonnet|haiku|fable|mythos)\b`

	// agentAddress matches the addresses of other coding agents.
	agentAddress = addressStart + `(?:` +
		`cursoragent@cursor\.com` +
		`|(?:noreply|codex)@openai\.com` +
		`|copilot@(?:github\.com|users\.noreply\.github\.com)` +
		`|(?:openhands|opendevin)@all-hands\.dev` +
		`|noreply@opencode\.ai|opencode@sst\.dev` +
		`|crush@charm\.land` +
		`|(?:oz-)?agent@warp\.dev` +
		`|qwen-coder ?@alibabacloud\.com|noreply@qwen\.ai` +
		`|(?:noreply|aider)@aider\.chat` +
		`|roomote@roocode\.com` +
		`|amp@ampcode\.com` +
		`|vibe@mistral\.ai` +
		`|noreply@coderabbit\.ai` +
		`|(?:noreply|codeium|windsurf|cascade)@(?:codeium|windsurf)\.com` +
		`|` + agentApp + `\[bot\]@users\.noreply\.github\.com` +
		`)` + addressEnd

	// agentApp matches the GitHub app name of a coding agent, without "[bot]".
	agentApp = `(?:copilot-swe-agent|cursor|chatgpt-codex-connector|gemini-code-assist|gemini-cli` +
		`|google-labs-jules|devin-ai-integration|opencode-agent|factory-droid|roomote(?:-v0)?|qwen-code` +
		`|coderabbitai|ellipsis-dev|greptile-apps|cubic-dev-ai|sweep-ai|codegen-sh` +
		`|gpt-engineer-app|lovable-dev|v0|amazon-q-developer|kiro-agent|jetbrains-junie)`

	// agentName matches names that only a tool commits under. Use it where the
	// name is followed by an address or a model.
	agentName = `(?:(?:github )?copilot(?: app| autofix[^<]*)?|(?:openai )?codex(?: cli)?|cursor agent|chatgpt` +
		`|gemini(?: cli| code assist)|qwen[- ]coder|opencode|aider|roo code)`

	// toolName matches tools as they name themselves in a footer or an
	// attribution trailer. Claude has rules of its own.
	toolName = `(?:` + unnamedTool + `|` + namedTool + `)`

	// namedTool matches the tools that share a name with people.
	namedTool = `(?:(?:google )?jules|devin|cline|trae|kimi|junie|kiro|oz)`

	// unnamedTool matches the others.
	unnamedTool = `(?:(?:openai )?codex|chatgpt|gpt-\d[\w.-]*|cursor|(?:github )?copilot|gemini|amp` +
		`|openhands|opencode|(?:charm )?crush|(?:factory )?droid|replit|lovable|warp|qwen|aider` +
		`|roo code|augment|windsurf|cascade|v0|goose|grok|amazon q|kilo code|qoder|deepseek)`

	// toolModel follows a name that is certain to be a tool's: a product, a
	// model or a version.
	toolModel = `(?:[ -](?:code|cli|chat|agent|ai|opus|sonnet|haiku|fable|mythos|composer)\b|\s*[:/]|[ -]?[vk]?\d)`

	// toolEnd follows a name with nothing after it that could be a surname.
	toolEnd = `\s*(?:$|[(,;]|(?:via|with)\b)`

	// toolLink matches a Markdown link to a tool that ends its line. The text
	// of the link, or a remark in parentheses after it, can wrap.
	toolLink = `\[(?:` + unnamedTool + `\b[^\]\n]*|` + namedTool + `(?: (?:ai|cli|agent|code))?)(?:$|\](?:[(\[][^)\]\n]*[)\]])?(?:\s*\([^)\n]*\)?)?` + markup + `$)`

	// markup matches what can surround a footer: Markdown, emoji, HTML tags.
	markup = `(?:<[^>\n]*>|[^\p{L}\p{N}\n])*`

	// thisChange matches the optional start of a footer that is a sentence.
	thisChange = `(?:this (?:pr|pull request|commit|change) (?:was|is) )?`

	// agentBranch matches the branch prefixes that agents use by default.
	agentBranch = `(?:claude|codex|cursor|copilot|devin|jules|opencode|openhands)/`

	// chatLink matches the address of a conversation or an agent run. Such a
	// link is private to an account, or publishes the conversation.
	chatLink = `(?:` +
		`claude\.ai/(?:code/session_|share/|chat/)[\w-]+` +
		`|chatgpt\.com/(?:share/|c/|codex/(?:cloud/)?tasks/)[\w-]+` +
		`|chat\.openai\.com/(?:share|c)/[\w-]+` +
		`|cursor\.com/(?:background-agent\?bcid=|agents/bc-|agents\?id=bc-)` +
		`|app\.devin\.ai/sessions/\w+` +
		`|jules\.google\.com/(?:task|session)/\w+` +
		`|ampcode\.com/threads/t-` +
		`|app\.warp\.dev/conversation/` +
		`|gemini\.google\.com/share/\w+|g\.co/gemini/share/\w+` +
		`|grok\.com/share/` +
		`)`
)
