package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The rules of a folder that the Workspace binds by a link stand under the name
// the person gave, though the Daemon knows them by the real folder.
func TestTheViewListsTheRulesOfAFolderBoundByALink(t *testing.T) {
	const place, theirs = "/Volumes/Archive/2026", "Put each receipt in the folder of its month."
	r := spaceSide(t)
	r.daemon.spaces.set(func(f *fakeSpaces) { f.list[2].Folders = []contract.WorkspaceFolder{{Path: "~/Bills", Dir: place}} })
	r.daemon.rules.mu.Lock()
	r.daemon.rules.kept = []contract.AtomicRuleInfo{{
		Slug: "months", Layer: contract.RuleScopeWorkspace, Body: theirs, Enabled: true,
		Source: place, Path: place + "/.gotato/rules/months.md",
	}}
	r.daemon.rules.mu.Unlock()
	r.app.spaces.list.reload()
	r.until("the list loads", func() bool { return len(r.app.spaces.list.Peek().Workspaces[2].Folders) == 1 })
	r.app.spaces.open("taxes")
	r.until("the rule shows", func() bool { return r.shows(theirs) })
	if texts := r.tt.Texts(); countText(texts, "Bills") != 2 || r.tt.HasExactText("2026") || r.shows(place) {
		t.Errorf("the folder is not named as the person named it: %q", texts)
	}
}

// A folder that was just added stands without rules until the Daemon says where
// it leads: the rules that name no place are those of every project.
func TestAFolderThatIsBeingAddedHasNoRules(t *testing.T) {
	const everywhere = "Ask before every git push."
	r := spaceSide(t)
	r.daemon.rules.mu.Lock()
	r.daemon.rules.kept = keptSample()
	r.daemon.rules.mu.Unlock()
	r.app.spaces.open("taxes")
	r.until("the rules are read", func() bool { return len(r.app.rules.Peek().Rules) > 0 })
	gate := make(chan struct{})
	r.daemon.spaces.set(func(f *fakeSpaces) { f.gate = gate })
	r.app.cfg.PickFolder = func(string) (string, bool) { return "/Users/sam/Desktop", true }
	if err := r.tt.Click("Add folder…"); err != nil {
		t.Fatal(err)
	}
	r.until("the folder shows", func() bool { return r.shows("Desktop") })
	if r.shows(everywhere) {
		t.Errorf("a rule of every project stands under the new folder: %q", r.tt.Texts())
	}
	close(gate)
	r.until("the folder has its place", func() bool {
		folders := r.app.spaces.list.Peek().Workspaces[2].Folders
		return folders[len(folders)-1].Dir != ""
	})
}
