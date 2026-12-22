package registry

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestEmptyLayersGiveTheFixedInstruction(t *testing.T) {
	l := newLayout(t)
	snap := current(t, l.registry(), l.workspace)
	wantGlobal := preamble + "\n\n" + collaborationSection + "\n\n" + toolsSection + "\n\n" + rulesSection + "\n\n" + environmentSection()
	wantWorkspace := "<workspace>\n" + l.workspace + "\n</workspace>"
	if snap.Instruction != wantGlobal || snap.WorkspaceContext != wantWorkspace || len(snap.Blocks) != 0 {
		t.Errorf("instruction =\n%s\nworkspace =\n%s\nwant\n%s\n---\n%s", snap.Instruction, snap.WorkspaceContext, wantGlobal, wantWorkspace)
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
		"gotato config --help",
		"Settings",
		"<environment>\nOS: ",
		"without a final update_session call",
		"Rules in <instructions> are already loaded",
		"load listed <skills> with call",
	} {
		if !strings.Contains(snap.Instruction, want) {
			t.Errorf("instruction omits %q:\n%s", want, snap.Instruction)
		}
	}
	// A person with no MCP server pays for no word about them.
	if strings.Contains(strings.ToLower(snap.Instruction), "mcp") {
		t.Errorf("the fixed instruction speaks of MCP servers:\n%s", snap.Instruction)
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

// Neither instruction lists spawn, send, peek and control with the tools a
// request declares: a notice defines them. Only how to collaborate tells the two
// apart.
func TestGlobalInstructionWithoutSubagentsOmitsCollaboration(t *testing.T) {
	full := GlobalInstruction()
	trimmed := GlobalInstructionWithoutSubagents()
	if got := strings.Replace(full, collaborationSection+"\n\n", "", 1); got != trimmed || full == trimmed {
		t.Errorf("without its collaboration section the instruction is\n%s\nwant\n%s", got, trimmed)
	}
	for _, part := range []string{"<collaboration>", "`spawn`", "`send`", "`peek`"} {
		if !strings.Contains(full, part) {
			t.Errorf("GlobalInstruction omits %q", part)
		}
	}
	for _, word := range []string{"spawn", "send", "peek", "control", "collaborat"} {
		if strings.Contains(trimmed, word) {
			t.Errorf("GlobalInstructionWithoutSubagents still speaks of %q:\n%s", word, trimmed)
		}
	}
	for name, instruction := range map[string]string{"full": full, "trimmed": trimmed} {
		for _, listed := range []string{"- spawn:", "- send:", "- peek:", "- control:"} {
			if strings.Contains(instruction, listed) {
				t.Errorf("the %s instruction lists %q as a declared tool", name, listed)
			}
		}
		for _, keep := range []string{"- read:", "- bash:", "- pick:", "- call:", "<rules>", "<environment>"} {
			if !strings.Contains(instruction, keep) {
				t.Errorf("the %s instruction dropped %q", name, keep)
			}
		}
	}
}

// rendered combines the global instruction and the per-workspace session
// context, matching the golden layout of a plain folder.
func rendered(snap *Snapshot) string {
	return snap.Instruction + "\n\n" + snap.WorkspaceContext
}
