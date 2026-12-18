package registry

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestEmptyLayersGiveTheFixedInstruction(t *testing.T) {
	l := newLayout(t)
	snap := current(t, l.registry(), l.workspace)
	want := preamble + "\n\n" + toolsSection + "\n\n" + rulesSection + "\n\n" + environmentSection() + "\n\n<workspace>\n" + l.workspace + "\n</workspace>"
	if snap.Instruction != want || len(snap.Blocks) != 0 {
		t.Errorf("instruction =\n%s\nwant\n%s", snap.Instruction, want)
	}
	if len(snap.Rules)+len(snap.Skills)+len(snap.Folders)+len(snap.Problems) != 0 {
		t.Errorf("snapshot = %+v, want no rules, skills, folders or problems", snap)
	}
	if snap.Hash == "" || snap.Workspace != l.workspace {
		t.Errorf("hash %q workspace %q", snap.Hash, snap.Workspace)
	}
}

func TestInstructionDocumentsUserConfigurationFiles(t *testing.T) {
	l := newLayout(t)
	snap := current(t, l.registry(), l.workspace)
	for _, want := range []string{
		"~/.config/gotato/",
		"models.json",
		"anthropic-messages",
		"openai-responses",
		"openai-chat-completions",
		"google-gemini",
		"mcp.json",
		"mcpServers",
		"~/.config/gotato/env",
		"Settings",
		"<environment>\nOS: ",
		"without a final update_session call",
		"Rules in <instructions> are already loaded",
		"load listed <skills> with load_skill",
	} {
		if !strings.Contains(snap.Instruction, want) {
			t.Errorf("instruction omits %q:\n%s", want, snap.Instruction)
		}
	}
}

func TestTheInstructionIsTheSameOnASecondBuild(t *testing.T) {
	l := newLayout(t)
	writeFile(t, filepath.Join(l.global, "AGENTS.md"), "g")
	writeFile(t, filepath.Join(l.workspace, "AGENTS.md"), "w")
	writeFile(t, filepath.Join(l.workspace, "sub", "AGENTS.md"), "f")
	for _, name := range []string{"c", "a", "b"} {
		writeFile(t, filepath.Join(l.global, "skills", name, "SKILL.md"), skillFile(name, "skill "+name, "x"))
	}
	first := current(t, l.registry(), l.workspace)
	second := current(t, l.registry(), l.workspace)
	if first == second {
		t.Fatal("two registries share a snapshot")
	}
	if rendered(first) != rendered(second) || first.Hash != second.Hash {
		t.Errorf("instruction differs between builds:\n%s\n---\n%s", rendered(first), rendered(second))
	}
}

// rendered is the system instruction the model receives for snap, laid out as
// the core lays out an instruction and its blocks; the pinned request of
// TestTheContextBuilderSetsThePinnedInstruction holds these bytes.
func rendered(snap *Snapshot) string {
	text := snap.Instruction
	for i, block := range snap.Blocks {
		sep := "\n"
		if i == 0 {
			sep = "\n\n"
		}
		keys := make([]string, 0, len(block.Attrs))
		for key := range block.Attrs {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		open := "<" + block.Tag
		for _, key := range keys {
			open += " " + key + `="` + block.Attrs[key] + `"`
		}
		body := block.Text
		if strings.Contains(body, "\n") {
			body = "\n" + body + "\n"
		}
		text += sep + open + ">" + body + "</" + block.Tag + ">"
	}
	return text
}
