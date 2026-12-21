package registry

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/rules"
)

// preamble opens every instruction.
const preamble = "You are Gotato, an agent that works on the person's computer through a small set of tools. You read and change files, run commands, and report back plainly."

// coreToolsList holds the harness's always-on tools.
const coreToolsList = `- read: read a file, with offset and limit for a large one
- write: create a file or replace all of its content
- edit: replace exact pieces of text in a file
- bash: run a shell command in the workspace; search with rg, fd or find; pass background=true for a server or a watcher
- web_search: search the web
- web_fetch: read a web page
- update_session: say what the task is and where you are in it
- load_skill: load the instructions of a skill listed below
- mcp_search: list live MCP servers or inspect full schemas of MCP tools
- call_tool: invoke an MCP tool by qualified name (server.tool) with JSON arguments`

// subagentToolsList holds the harness's multi-agent orchestration tools.
const subagentToolsList = `- spawn: start a lightweight parallel session (inline wait by default, or background notify, independent detach, delayed after, or recurring every/cron; optional output format or "none" for completion-only) to read docs, locate code, pull logs, run external CLIs, or work in parallel without bloating this context
- send: send a message to another session in the same collaboration group (steer, interrupt, or queue; notify_only or must_respond)`

// toolsSection names the harness's tools.
const toolsSection = "<tools>\n" + coreToolsList + "\n" + subagentToolsList + "\n</tools>"

// toolsSectionWithoutSubagents names the harness's tools when subagents are disabled.
const toolsSectionWithoutSubagents = "<tools>\n" + coreToolsList + "\n</tools>"

// coreRulesList holds the harness's always-on rules.
const coreRulesList = `- Read a file before you change it, and change only what the task needs.
- Use edit to change a file that exists, and write for a new file.
- Nobody approves a tool call before it runs. The person watches and can stop you, so say what you are about to do when it is risky, and never destroy work the task did not ask you to destroy.
- On a task of several steps, call update_session once at the start with a title and the steps, and update it alongside your other tool calls when a step changes state. Never spend a turn on update_session alone; when all work and verification are done, reply directly without a final update_session call. Skip it for a question you can answer at once.
- Rules in <instructions> are already loaded — do not re-read them. Read a <folder_instructions> file only before working in that folder, and load listed <skills> with load_skill rather than reading skill files directly.
- Use only the argument names in each tool's schema.
- Keep temporary files in your Scratchpad. Use $GOTATO_SCRATCHPAD/script.py in shell commands and as a path for read, write or edit, with no leading slash. It goes away with the conversation.
- User configuration lives in ~/.config/gotato/: models.json configures providers (providers.<id> with name, wire: anthropic-messages|openai-responses|openai-chat-completions|google-gemini, endpoint, key, env, models) and default/show/soft_ceiling_tokens; mcp.json configures MCP servers under mcpServers (command/args/env or url/headers, disabled, disabledTools). API keys belong in ~/.config/gotato/env or Settings — never ask the person to paste a key in the conversation.
- After a change, prove it: run the test or the command that shows it works.
- Batch independent read or search tool calls in parallel within a single turn.
- Answer in the person's language, briefly, and give file paths where they help.`

// subagentRulesList holds the harness's delegation rule when subagents are enabled.
const subagentRulesList = `- When a task splits into multiple independent reads, searches, doc reviews, or subsystem investigations, prefer parallel spawn calls so each subagent returns concise findings without bloating the main context; synthesize their findings directly instead of re-reading the same files. Pass output when you need a fixed format or "none" when only completion matters, and a lower effort for simple lookups. For small local checks or sequential edits, work directly.`

// rulesSection holds the harness's own rules.
const rulesSection = "<rules>\n" + coreRulesList + "\n" + subagentRulesList + "\n</rules>"

// rulesSectionWithoutSubagents holds the harness's rules when subagents are disabled.
const rulesSectionWithoutSubagents = "<rules>\n" + coreRulesList + "\n</rules>"

// hostOS names the operating system the harness runs on, so shell commands use
// flags the host's userland accepts (such as BSD vs GNU flags).
func hostOS(goos string) string {
	switch goos {
	case "darwin":
		return "macOS (darwin; BSD userland)"
	case "linux":
		return "Linux (linux)"
	case "windows":
		return "Windows (windows)"
	default:
		return goos
	}
}

// environmentSection renders the fixed host environment block.
func environmentSection() string {
	return "<environment>\nOS: " + hostOS(runtime.GOOS) + "\n</environment>"
}

// GlobalInstruction returns the static system instruction shared across all
// workspaces and Sessions. It contains no workspace path, project rules, or
// skill catalog so the top-level provider prefix stays invariant across
// Sessions, hot reloads, and compactions.
func GlobalInstruction() string {
	return strings.Join([]string{preamble, toolsSection, rulesSection, environmentSection()}, "\n\n")
}

// GlobalInstructionWithoutSubagents returns the static system instruction with
// the spawn and send tool descriptions and delegation rule omitted.
func GlobalInstructionWithoutSubagents() string {
	return strings.Join([]string{preamble, toolsSectionWithoutSubagents, rulesSectionWithoutSubagents, environmentSection()}, "\n\n")
}

type renderInput struct {
	workspace        string
	defaultWorkspace string
	named            *Named
	fileRules        []ruleText
	atomicRules      []rules.Rule
	folders          []string
	skills           []Skill
}

type renderOutput struct {
	wsSection    string
	alwaysOnText string
	foldersText  string
	skillsText   string
	wsContext    string
	blocks       []core.ContextBlock
}

// render compiles the per-workspace session context (workspace block,
// instructions, active always-on atomic rules, folder instructions, and skills).
// The same inputs give the same bytes so snapshots and replays stay deterministic.
func render(in renderInput) renderOutput {
	out := renderOutput{wsSection: renderWorkspaceBlock(in.workspace, in.defaultWorkspace, in.named)}
	var sections []string
	for _, rule := range in.fileRules {
		out.blocks = append(out.blocks, core.ContextBlock{Tag: "instructions", Attrs: map[string]string{"layer": string(rule.Layer), "path": rule.Path}, Text: rule.text})
		sections = append(sections, wrapTag("instructions", fmt.Sprintf(` layer="%s" path="%s"`, rule.Layer, strings.ReplaceAll(rule.Path, `"`, `&quot;`)), rule.text))
	}
	if out.alwaysOnText = rules.RenderAlwaysOn(in.atomicRules); out.alwaysOnText != "" {
		out.blocks = append(out.blocks, core.ContextBlock{Tag: "user_rules", Text: out.alwaysOnText})
		sections = append(sections, out.alwaysOnText)
	}
	if len(in.folders) > 0 {
		text := renderFolderLines(in.folders)
		out.blocks = append(out.blocks, core.ContextBlock{Tag: "folder_instructions", Text: text})
		out.foldersText = wrapTag("folder_instructions", "", text)
		sections = append(sections, out.foldersText)
	}
	if len(in.skills) > 0 {
		text := renderSkillLines(in.skills)
		out.blocks = append(out.blocks, core.ContextBlock{Tag: "skills", Text: text})
		out.skillsText = wrapTag("skills", "", text)
		sections = append(sections, out.skillsText)
	}
	out.wsContext = out.wsSection
	if len(sections) > 0 {
		out.wsContext += "\n\n" + strings.Join(sections, "\n")
	}
	return out
}

func renderWorkspaceBlock(workspace, defaultWorkspace string, named *Named) string {
	if named != nil {
		return workspaceSection(workspace, named)
	}
	if workspace != "" {
		return "<workspace>\n" + workspace + "\n</workspace>"
	}
	if defaultWorkspace != "" {
		return "<workspace>\nUnbound conversation (no project folder or named Workspace assigned yet).\nDefault working directory: " + inline(defaultWorkspace) + "\n</workspace>"
	}
	return "<workspace>\nUnbound conversation (no project folder or named Workspace assigned yet).\n</workspace>"
}

func renderFolderLines(folders []string) string {
	var b strings.Builder
	b.WriteString("Read the file before you work in its folder:")
	for _, folder := range folders {
		b.WriteString("\n- " + folder)
	}
	return b.String()
}

func renderSkillLines(skills []Skill) string {
	var b strings.Builder
	b.WriteString("Load a skill with load_skill before you follow it:")
	for _, skill := range skills {
		b.WriteString("\n- " + skill.Name + ": " + skill.Description)
	}
	return b.String()
}

func wrapTag(tag, attrs, body string) string {
	if strings.Contains(body, "\n") {
		return fmt.Sprintf("<%s%s>\n%s\n</%s>", tag, attrs, body, tag)
	}
	return fmt.Sprintf("<%s%s>%s</%s>", tag, attrs, body, tag)
}
