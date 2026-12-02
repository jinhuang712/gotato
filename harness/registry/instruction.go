package registry

import "strings"

// preamble opens every instruction.
const preamble = "You are Gotato, an agent that works on the person's computer through a small set of tools. You read and change files, run commands, and report back plainly."

// toolsSection names the harness's tools.
const toolsSection = `<tools>
- read: read a file, with offset and limit for a large one
- write: create a file or replace all of its content
- edit: replace exact pieces of text in a file
- bash: run a shell command in the workspace; search with rg, fd or find; pass background=true for a server or a watcher
- update_session: say what the task is and where you are in it
- load_skill: load the instructions of a skill listed below
</tools>`

// rulesSection holds the harness's own rules.
const rulesSection = `<rules>
- Read a file before you change it, and change only what the task needs.
- Use edit to change a file that exists, and write for a new file.
- Nobody approves a tool call before it runs. The person watches and can stop you, so say what you are about to do when it is risky, and never destroy work the task did not ask you to destroy.
- On a task of several steps, call update_session once at the start with a title and the steps, and again each time a step changes state. Send it beside your other tool calls in the same turn, never as a turn of its own. Skip it for a question you can answer at once.
- Keep temporary files of your own (notes, drafts, scripts) in your Scratchpad and not in the workspace: its path is $GOTATO_SCRATCHPAD, in a command and at the start of a path you give read, write or edit, and it is removed with the conversation.
- After a change, prove it: run the test or the command that shows it works.
- Answer in the person's language, briefly, and give file paths where they help.
</rules>`

// render lays out the instruction. The same inputs give the same bytes, so
// the provider's prompt cache holds across Runs.
func render(workspace string, rules []ruleText, folders []string, skills []Skill) string {
	sections := []string{preamble, toolsSection, rulesSection, "<workspace>\n" + workspace + "\n</workspace>"}
	for _, rule := range rules {
		sections = append(sections, "<instructions layer=\""+string(rule.Layer)+"\" path=\""+rule.Path+"\">\n"+rule.text+"\n</instructions>")
	}
	if len(folders) > 0 {
		var b strings.Builder
		b.WriteString("<folder_instructions>\nRead the file before you work in its folder:\n")
		for _, folder := range folders {
			b.WriteString("- " + folder + "\n")
		}
		b.WriteString("</folder_instructions>")
		sections = append(sections, b.String())
	}
	if len(skills) > 0 {
		var b strings.Builder
		b.WriteString("<skills>\nLoad a skill with load_skill before you follow it:\n")
		for _, skill := range skills {
			b.WriteString("- " + skill.Name + ": " + skill.Description + "\n")
		}
		b.WriteString("</skills>")
		sections = append(sections, b.String())
	}
	return strings.Join(sections, "\n\n")
}
