package registry

import (
	"runtime"
	"strings"

	"github.com/jinhuang712/gotato/core"
)

// preamble opens every instruction.
const preamble = "You are Gotato, an agent that works on the person's computer through a small set of tools. You read and change files, run commands, and report back plainly."

// toolsSection names the harness's tools.
const toolsSection = `<tools>
- read: read a file, with offset and limit for a large one
- write: create a file or replace all of its content
- edit: replace exact pieces of text in a file
- bash: run a shell command in the workspace; search with rg, fd or find; pass background=true for a server or a watcher
- web_search: search the web
- web_fetch: read a web page
- update_session: say what the task is and where you are in it
- load_skill: load the instructions of a skill listed below
</tools>`

// rulesSection holds the harness's own rules.
const rulesSection = `<rules>
- Read a file before you change it, and change only what the task needs.
- Use edit to change a file that exists, and write for a new file.
- Nobody approves a tool call before it runs. The person watches and can stop you, so say what you are about to do when it is risky, and never destroy work the task did not ask you to destroy.
- On a task of several steps, call update_session once at the start with a title and the steps, and update it alongside your other tool calls when a step changes state. Never spend a turn on update_session alone; when all work and verification are done, reply directly without a final update_session call. Skip it for a question you can answer at once.
- Rules in <instructions> are already loaded — do not re-read them. Read a <folder_instructions> file only before working in that folder, and load listed <skills> with load_skill rather than reading skill files directly.
- Keep temporary files of your own (notes, drafts, scripts) in your Scratchpad and not in the workspace: its path is $GOTATO_SCRATCHPAD, in a command and at the start of a path you give read, write or edit, and it is removed with the conversation.
- User configuration lives in ~/.config/gotato/: models.json configures providers (providers.<id> with name, wire: anthropic-messages|openai-responses|openai-chat-completions|google-gemini, endpoint, key, env, models) and default/show/soft_ceiling_tokens; mcp.json configures MCP servers under mcpServers (command/args/env or url/headers, disabled, disabledTools). API keys belong in ~/.config/gotato/env or Settings — never ask the person to paste a key in the conversation.
- After a change, prove it: run the test or the command that shows it works.
- Answer in the person's language, briefly, and give file paths where they help.
</rules>`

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

// render lays out the instruction: its fixed text, and a tagged block for each
// rule file, the Folder list and the skill list, which the core puts after it,
// so the size of each reads apart in the Context's parts. The same inputs give
// the same bytes, so the provider's prompt cache holds across Runs.
func render(workspace string, named *Named, rules []ruleText, folders []string, skills []Skill) (string, []core.ContextBlock) {
	section := "<workspace>\n" + workspace + "\n</workspace>"
	if named != nil {
		section = workspaceSection(workspace, named)
	}
	instruction := strings.Join([]string{preamble, toolsSection, rulesSection, environmentSection(), section}, "\n\n")
	var blocks []core.ContextBlock
	for _, rule := range rules {
		blocks = append(blocks, core.ContextBlock{Tag: "instructions", Attrs: map[string]string{"layer": string(rule.Layer), "path": rule.Path}, Text: rule.text})
	}
	if len(folders) > 0 {
		var b strings.Builder
		b.WriteString("Read the file before you work in its folder:")
		for _, folder := range folders {
			b.WriteString("\n- " + folder)
		}
		blocks = append(blocks, core.ContextBlock{Tag: "folder_instructions", Text: b.String()})
	}
	if len(skills) > 0 {
		var b strings.Builder
		b.WriteString("Load a skill with load_skill before you follow it:")
		for _, skill := range skills {
			b.WriteString("\n- " + skill.Name + ": " + skill.Description)
		}
		blocks = append(blocks, core.ContextBlock{Tag: "skills", Text: b.String()})
	}
	return instruction, blocks
}
