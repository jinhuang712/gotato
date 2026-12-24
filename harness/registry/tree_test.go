package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

func link(t *testing.T, to, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(to, path); err != nil {
		t.Fatal(err)
	}
}

// A repository that links its instructions or a skill to a file outside it, such
// as one with the person's keys, has nothing of that file read, and the person is
// told of each.
func TestALinkOutOfAWorkspaceIsNotRead(t *testing.T) {
	l := newLayout(t)
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "netrc"), "a secret")
	writeFile(t, filepath.Join(outside, "SKILL.md"), skillFile("theirs", "a secret", "a secret"))
	skills := filepath.Join(l.workspace, contract.FolderSettingsDir, contract.SkillsDir)
	link(t, filepath.Join(outside, "netrc"), filepath.Join(l.workspace, "AGENTS.md"))
	link(t, outside, filepath.Join(skills, "theirs"))
	writeFile(t, filepath.Join(skills, "ours", "SKILL.md"), skillFile("ours", "Fine", "body"))
	snap := current(t, l.registry(), l.workspace)
	if len(snap.InstructionFiles) != 0 || len(snap.Skills) != 1 || snap.Skills[0].Name != "ours" || strings.Contains(rendered(snap), "secret") {
		t.Errorf("a file outside is read: %+v and %+v", snap.InstructionFiles, snap.Skills)
	}
	want := []string{
		filepath.Join(l.workspace, "AGENTS.md") + ": is a link that leads out of the folder, so it is not read",
		filepath.Join(skills, "theirs", "SKILL.md") + ": is a link that leads out of the folder, so it is not read",
	}
	if len(snap.Problems) != 2 || snap.Problems[0] != want[0] || snap.Problems[1] != want[1] {
		t.Errorf("problems = %q, want %q", snap.Problems, want)
	}
}

// The folder of the skills is held to the same, and names one problem.
func TestSkillsLinkedOutOfAWorkspaceAreNotListed(t *testing.T) {
	l := newLayout(t)
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "theirs", "SKILL.md"), skillFile("theirs", "d", "b"))
	link(t, outside, filepath.Join(l.workspace, contract.FolderSettingsDir, contract.SkillsDir))
	if snap := current(t, l.registry(), l.workspace); len(snap.Skills) != 0 || len(snap.Problems) != 1 {
		t.Errorf("skills %+v, problems %q, want none and one", snap.Skills, snap.Problems)
	}
}

// A link that stays in the workspace is followed, however it is written and
// however the workspace itself is reached.
func TestALinkWithinAWorkspaceIsFollowed(t *testing.T) {
	l := newLayout(t)
	reached := filepath.Join(t.TempDir(), "link")
	link(t, l.workspace, reached)
	writeFile(t, filepath.Join(l.workspace, "docs", "agents.md"), "be brief")
	for _, to := range []string{filepath.Join("docs", "agents.md"), filepath.Join(l.workspace, "docs", "agents.md")} {
		link(t, to, filepath.Join(l.workspace, "AGENTS.md"))
		for _, workspace := range []string{l.workspace, reached} {
			snap := current(t, l.registry(), workspace)
			if len(snap.InstructionFiles) != 1 || snap.InstructionFiles[0].Text != "be brief" || len(snap.Problems) != 0 {
				t.Errorf("AGENTS.md -> %s in %s: %+v, problems %q", to, workspace, snap.InstructionFiles, snap.Problems)
			}
		}
		if err := os.Remove(filepath.Join(l.workspace, "AGENTS.md")); err != nil {
			t.Fatal(err)
		}
	}
}

// The person's own folder may link anywhere, and so may a named Workspace below
// it: they made the links themselves.
func TestTheLinksOfThePersonsOwnFolderAreFollowed(t *testing.T) {
	l := newLayout(t)
	dotfiles := t.TempDir()
	writeFile(t, filepath.Join(dotfiles, "agents.md"), "be brief")
	writeFile(t, filepath.Join(dotfiles, "skill", "SKILL.md"), skillFile("mine", "Mine", "body"))
	named := filepath.Join(l.global, "workspaces", "w")
	link(t, filepath.Join(dotfiles, "agents.md"), filepath.Join(l.global, "AGENTS.md"))
	link(t, filepath.Join(dotfiles, "skill"), filepath.Join(l.global, contract.SkillsDir, "mine"))
	link(t, filepath.Join(dotfiles, "agents.md"), filepath.Join(named, "AGENTS.md"))
	snap := current(t, l.registry(), named)
	if len(snap.InstructionFiles) != 2 || len(snap.Skills) != 1 || len(snap.Problems) != 0 {
		t.Errorf("read %+v and %+v, problems %q", snap.InstructionFiles, snap.Skills, snap.Problems)
	}
}
