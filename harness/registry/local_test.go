package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFolderRulesAreListedWithinTheirLimits(t *testing.T) {
	l := newLayout(t)
	for _, dir := range []string{"a", "a/b/c", "a/b/c/d", ".hidden", "node_modules/x", "vendor", "testdata", "z"} {
		writeFile(t, filepath.Join(l.workspace, dir, "AGENTS.md"), "folder")
	}
	writeFile(t, filepath.Join(l.workspace, "AGENTS.md"), "top")
	snap := current(t, l.registry(), l.workspace)
	want := []string{"a/AGENTS.md", "a/b/c/AGENTS.md", "z/AGENTS.md"}
	if strings.Join(snap.Folders, ",") != strings.Join(want, ",") {
		t.Errorf("folders = %v, want %v", snap.Folders, want)
	}
	section := "<folder_instructions>\nRead the file before you work in its folder:\n- a/AGENTS.md\n- a/b/c/AGENTS.md\n- z/AGENTS.md\n</folder_instructions>"
	if !strings.Contains(rendered(snap), section) || strings.Contains(rendered(snap), "folder\n") {
		t.Errorf("instruction lacks the folder list or holds a folder file:\n%s", rendered(snap))
	}
}

// The folders of the last level are looked into for the one name, and not
// listed, which no answer may show: a name that differs in case, which macOS
// takes for the same, and a folder that cannot be read.
func TestALastFolderIsReadAsTheOthers(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	l := newLayout(t)
	writeFile(t, filepath.Join(l.workspace, "a/b/small", "agents.md"), "another name")
	writeFile(t, filepath.Join(l.workspace, "a/b/theirs", "AGENTS.md"), "folder")
	closed := filepath.Join(l.workspace, "a/b/closed")
	writeFile(t, filepath.Join(closed, "AGENTS.md"), "folder")
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o700) })
	snap := current(t, l.registry(), l.workspace)
	if want := []string{"a/b/theirs/AGENTS.md"}; !slices.Equal(snap.Folders, want) {
		t.Errorf("folders = %v, want %v", snap.Folders, want)
	}
	if len(snap.Problems) != 1 || snap.Problems[0].Path != closed {
		t.Errorf("problems = %v, want one of %s", snap.Problems, closed)
	}
}

func TestFolderRulesStopAtTheirCount(t *testing.T) {
	l := newLayout(t)
	for i := range maxFolders + 5 {
		writeFile(t, filepath.Join(l.workspace, fmt.Sprintf("d%03d", i), "AGENTS.md"), "x")
	}
	snap := current(t, l.registry(), l.workspace)
	if len(snap.Folders) != maxFolders || snap.Folders[0] != "d000/AGENTS.md" {
		t.Errorf("folders = %d starting %v, want %d from d000", len(snap.Folders), snap.Folders[:1], maxFolders)
	}
	if len(snap.Problems) != 1 {
		t.Errorf("problems = %v, want one about the limit", snap.Problems)
	}
}

func TestAnUnreadableFileIsAProblem(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	l := newLayout(t)
	rule := filepath.Join(l.workspace, "AGENTS.md")
	writeFile(t, rule, "secret")
	writeFile(t, filepath.Join(l.global, "skills", "ok", "SKILL.md"), skillFile("ok", "Fine", "body"))
	locked := filepath.Join(l.global, "skills", "locked", "SKILL.md")
	writeFile(t, locked, skillFile("locked", "Locked", "body"))
	for _, path := range []string{rule, locked} {
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
	}
	snap := current(t, l.registry(), l.workspace)
	if len(snap.Problems) != 2 {
		t.Errorf("problems = %v, want the rule and the skill", snap.Problems)
	}
	if len(snap.InstructionFiles) != 0 || len(snap.Skills) != 1 {
		t.Errorf("rules %+v skills %+v, want no rule and the readable skill", snap.InstructionFiles, snap.Skills)
	}
}
