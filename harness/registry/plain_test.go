package registry

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// plainLayout writes the files of a plain folder: every kind of file a folder
// carries today.
func plainLayout(t *testing.T) layout {
	t.Helper()
	l := newLayout(t)
	writeFile(t, filepath.Join(l.global, "AGENTS.md"), "Global rule.\n")
	writeFile(t, filepath.Join(l.workspace, "CLAUDE.md"), "Workspace rule.\n")
	writeFile(t, filepath.Join(l.workspace, "sub", "AGENTS.md"), "Folder rule.\n")
	writeFile(t, filepath.Join(l.global, "skills", "note", "SKILL.md"), skillFile("note", "Global note", "g"))
	writeFile(t, filepath.Join(l.workspace, ".gotato", "skills", "note", "SKILL.md"), skillFile("note", "Workspace note", "w"))
	writeFile(t, filepath.Join(l.workspace, ".gotato", "skills", "other", "SKILL.md"), skillFile("other", "Another", "o"))
	return l
}

// plainGolden is the instruction of plainLayout with its two directories
// named as placeholders.
func plainGolden(l layout, snap *Snapshot) string {
	return strings.NewReplacer(l.global, "{{GLOBAL}}", l.workspace, "{{WORKSPACE}}", hostOS(runtime.GOOS), "{{OS}}").Replace(rendered(snap))
}

// The instruction of a conversation in a plain folder is the bytes that
// testdata/plain_instruction.golden holds, which the code wrote before named
// Workspaces existed: whether a function that names Workspaces is given or
// not, a folder it does not name changes by not one byte.
func TestAPlainFolderKeepsItsInstructionByteForByte(t *testing.T) {
	l := plainLayout(t)
	want, err := os.ReadFile(filepath.Join("testdata", "plain_instruction.golden"))
	if err != nil {
		t.Fatal(err)
	}
	configs := map[string]Config{
		"no function": {GlobalDir: l.global},
		"a function that names none": {GlobalDir: l.global, Named: func(string) (Named, bool) {
			return Named{Name: "Ignored", Folders: []NamedFolder{{Dir: l.global}}}, false
		}},
	}
	for name, cfg := range configs {
		if got := plainGolden(l, current(t, New(cfg), l.workspace)); got != string(want) {
			t.Errorf("%s: the instruction changed:\n%s\nwas\n%s", name, got, want)
		}
	}
}

// A rule file of white space still adds its block in a plain folder.
func TestAPlainFolderKeepsABlockForABlankRuleFile(t *testing.T) {
	l := newLayout(t)
	writeFile(t, filepath.Join(l.workspace, "AGENTS.md"), "  \n")
	snap := current(t, l.registry(), l.workspace)
	if len(blocksOf(snap)) != 1 || len(snap.InstructionFiles) != 1 {
		t.Errorf("blocks %d, rules %d, want 1 and 1", len(blocksOf(snap)), len(snap.InstructionFiles))
	}
}
