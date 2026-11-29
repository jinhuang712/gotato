package registry

import (
	"path/filepath"
	"testing"
)

func TestEmptyLayersGiveTheFixedInstruction(t *testing.T) {
	l := newLayout(t)
	snap := current(t, l.registry(), l.workspace)
	want := preamble + "\n\n" + toolsSection + "\n\n" + rulesSection + "\n\n<workspace>\n" + l.workspace + "\n</workspace>"
	if snap.Instruction != want {
		t.Errorf("instruction =\n%s\nwant\n%s", snap.Instruction, want)
	}
	if len(snap.Rules)+len(snap.Skills)+len(snap.Folders)+len(snap.Problems) != 0 {
		t.Errorf("snapshot = %+v, want no rules, skills, folders or problems", snap)
	}
	if snap.Hash == "" || snap.Workspace != l.workspace {
		t.Errorf("hash %q workspace %q", snap.Hash, snap.Workspace)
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
	if first.Instruction != second.Instruction || first.Hash != second.Hash {
		t.Errorf("instruction differs between builds:\n%s\n---\n%s", first.Instruction, second.Instruction)
	}
}
