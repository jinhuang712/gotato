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
	if texts := r.tt.Texts(); countText(texts, "Bills") != 2 || r.shows("2026") {
		t.Errorf("the folder is not named as the person named it: %q", texts)
	}
}
