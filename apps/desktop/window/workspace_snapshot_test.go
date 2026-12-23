package window

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The size a snapshot of the Workspace view is drawn at: it is high enough
// for the whole view, with every part of it.
const (
	spaceSnapWidth  = 1180
	spaceSnapHeight = 1040
)

// snapSpaces are the Workspaces of the design sheet: Taxes, with three
// folders and rules of six lines, Passport, folded in the sidebar, and
// Garden, which holds no conversation.
func snapSpaces() []contract.WorkspaceInfo {
	taxes := taxesSpace()
	taxes.Rules = "Answer in plain words, and keep the answers short.\n" +
		"Never move a file out of its folder.\n" +
		"Ask before you delete anything.\n" +
		"Name a scan with its date and its sender.\n" +
		"Keep the amounts in euros.\n" +
		"Say so when a receipt is hard to read."
	return []contract.WorkspaceInfo{
		{ID: "garden", Name: "Garden", Dir: gardenDir},
		{ID: "passport", Name: "Passport", Dir: "/Users/sam/.config/gotato/workspaces/passport", Folders: []contract.WorkspaceFolder{{Path: "~/Scans"}}},
		taxes,
	}
}

// snapSpaceSessions are the conversations of the design sheet: in Taxes, in
// Passport and in three plain folders.
func snapSpaceSessions() []contract.SessionInfo {
	ago := func(d time.Duration) time.Time { return fixedNow.Add(-d) }
	in := func(dir string) string { return "/Users/sam/" + dir }
	return []contract.SessionInfo{
		{ID: "t1", Title: "Sort the receipts of March", Workspace: taxesDir, UpdatedAt: ago(12 * time.Minute), CreatedAt: ago(3 * day)},
		{ID: "a2", Title: "Fix the login page", Workspace: in("my-site"), UpdatedAt: ago(40 * time.Minute), CreatedAt: ago(9 * day)},
		{ID: "t2", Title: "Find the form for the refund", Workspace: taxesDir, UpdatedAt: ago(3 * time.Hour), CreatedAt: ago(9 * day)},
		{ID: "p1", Title: "Renew the passport", Workspace: "/Users/sam/.config/gotato/workspaces/passport", UpdatedAt: ago(5 * time.Hour), CreatedAt: ago(2 * day)},
		{ID: "a4", Title: "A card for grandma", UpdatedAt: ago(26 * time.Hour), CreatedAt: ago(26 * time.Hour)},
		{ID: "a6", Title: "Sort the photos by place", Workspace: in("Photos"), UpdatedAt: ago(2 * day), CreatedAt: ago(3 * day)},
		{ID: "t3", Title: "Check the bank statements", Workspace: taxesDir, UpdatedAt: ago(4 * day), CreatedAt: ago(20 * day)},
	}
}

// snapSkills are the skills of Taxes and of its folders.
func snapSkills() []contract.SkillInfo {
	return []contract.SkillInfo{
		{Name: "Tax forms", Description: "Fill in the forms of a year from the receipts", Layer: "workspace", Path: taxesDir + "/.gotato/skills/forms/SKILL.md", Bytes: 2100},
		{Name: "Sort receipts", Description: "Sort the receipts of a folder by month and by sender", Layer: "folder", Path: "/Users/sam/Receipts/.gotato/skills/sort/SKILL.md", Bytes: 900},
	}
}

// spaceSnapApp is the sample App with the Workspaces and conversations of
// the design sheet, and the view p.
func spaceSnapApp(p Prefs) *App {
	a := sampleApp()
	a.spaces.list.Set(contract.WorkspaceList{Workspaces: snapSpaces()})
	a.spaces.heard = true
	a.convs.sessions.hear(snapSpaceSessions())
	a.prefs.Set(p)
	a.cfg.PickFolder = func(string) (string, bool) { return "", false }
	a.opener.reveal = func(string) {}
	return a
}

// snapSpaceView draws an App in both appearances after started has done what
// the snapshot shows.
func snapSpaceView(t *testing.T, name string, size image.Point, a *App, started func(*ui.Tester)) {
	t.Helper()
	snapEach(t, name, size, a.View, func(tt *ui.Tester) {
		tt.SetScale(snapScale)
		settle(tt)
		started(tt)
		settle(tt)
	})
}

// The sidebar with Workspaces: one open, one folded, one with no
// conversation, and three folders, with a header under the pointer, and
// with a view open.
func TestSnapshotSidebarWithWorkspaces(t *testing.T) {
	folded := Prefs{Folded: []string{"/Users/sam/.config/gotato/workspaces/passport"}}
	snapSide(t, "ws-side", spaceSnapApp(folded), nothing)
	snapSide(t, "ws-side-hover", spaceSnapApp(folded), func(tt *ui.Tester) {
		if err := tt.Hover("Taxes"); err != nil {
			t.Fatal(err)
		}
	})
	snapSide(t, "ws-side-hover-folded", spaceSnapApp(folded), func(tt *ui.Tester) {
		if err := tt.Hover("Passport"); err != nil {
			t.Fatal(err)
		}
	})
	a := spaceSnapApp(folded)
	a.spaces.target.Set(wsTarget{id: "taxes"})
	snapSide(t, "ws-side-open", a, nothing)
	snapSide(t, "ws-side-date", spaceSnapApp(Prefs{SideGroup: groupDate}), nothing)
	snapSide(t, "ws-side-menu", spaceSnapApp(folded), func(tt *ui.Tester) {
		if err := tt.RightClick("Taxes"); err != nil {
			t.Fatal(err)
		}
	})
}

// openedSpace is the App of the design sheet with the view of Taxes open, the
// skills loaded and the rules read.
func openedSpace() *App {
	a := spaceSnapApp(Prefs{Folded: []string{"/Users/sam/.config/gotato/workspaces/passport"}})
	a.spaces.skills.Set(snapSkills())
	w, _ := a.spaces.byID("taxes")
	a.spaces.draftOf(w)
	a.spaces.target.Set(wsTarget{id: "taxes"})
	return a
}

// The Workspace view: full, empty, with a conflict, with the second step of
// Delete, with a refusal beside the name, with rules of its own and of a
// folder, and with files of rules that are broken.
func TestSnapshotWorkspaceView(t *testing.T) {
	size := image.Pt(spaceSnapWidth, spaceSnapHeight)
	snapSpaceView(t, "ws-view", size, openedSpace(), nothing)
	a := openedSpace()
	a.spaces.target.Set(wsTarget{id: "garden"})
	a.spaces.skills.Set(nil)
	snapSpaceView(t, "ws-view-empty", size, a, nothing)
	a = openedSpace()
	a.spaces.rules["taxes"].text.Set("Answer in plain words, and keep the answers short.\nAlways write the date first.")
	a.spaces.rules["taxes"].conflict.Set(true)
	snapSpaceView(t, "ws-view-conflict", size, a, nothing)
	a = openedSpace()
	a.spaces.edit.confirm.Set(true)
	snapSpaceView(t, "ws-view-delete", size, a, nothing)
	a = openedSpace()
	w, _ := a.spaces.byID("taxes")
	w.Problems = []string{"The folder list could not be read: invalid character"}
	a.spaces.replace(w)
	a.spaces.edit.failed.Set(spaceFail{partName, "A Workspace of that name exists"})
	snapSpaceView(t, "ws-view-problems", size, a, nothing)
	a = openedSpace()
	snapSpaceView(t, "ws-view-hover", size, a, func(tt *ui.Tester) {
		if err := tt.Hover("~/Downloads"); err != nil {
			t.Fatal(err)
		}
	})
	a = openedSpace()
	months := contract.AtomicRuleInfo{
		Slug: "months", Layer: contract.RuleScopeWorkspace, Body: "Put each receipt in the folder of its month.",
		Source: "/Users/sam/Receipts", Path: "/Users/sam/Receipts/.gotato/rules/months.md", Paths: []string{"**/*.pdf"}, Enabled: true,
	}
	a.rules.list.Set(contract.AtomicRuleList{Rules: append(keptSample(), months)})
	snapSpaceView(t, "ws-view-rules", size, a, nothing)
	broken := []string{
		taxesDir + "/.gotato/rules/letters.md: rules: invalid: unclosed frontmatter",
		"/Users/sam/Receipts/.gotato/rules/names-of-the-receipts.md: rules: invalid: unknown frontmatter key \"prioritty\" at frontmatter line 3, " +
			"expected one of description, required, priority, enabled and paths",
		"rules: invalid: /Users/sam/Downloads/.gotato must not be a symlink",
		"/Volumes/Backup/Scans: open /Volumes/Backup/Scans: permission denied",
	}
	a = openedSpace()
	a.rules.list.Set(contract.AtomicRuleList{Rules: append(keptSample(), months), Problems: broken})
	snapSpaceView(t, "ws-view-rules-broken", size, a, nothing)
	a = openedSpace()
	a.rules.list.Set(contract.AtomicRuleList{Rules: []contract.AtomicRuleInfo{}, Problems: broken})
	snapSpaceView(t, "ws-view-rules-broken-only", size, a, nothing)
}

// Making a Workspace: the draft with a folder and a name typed, and empty.
func TestSnapshotMakingAWorkspace(t *testing.T) {
	size := image.Pt(spaceSnapWidth, spaceSnapHeight/2)
	a := spaceSnapApp(Prefs{})
	a.workspace.Set("/Users/sam/Receipts")
	a.spaces.openNew()
	snapSpaceView(t, "ws-new", size, a, nothing)
	a = spaceSnapApp(Prefs{})
	a.workspace.Set("/Users/sam/Receipts")
	a.spaces.openNew()
	a.spaces.edit.name.Set("Taxes 2026")
	snapSpaceView(t, "ws-new-typed", size, a, nothing)
}

// The panel that picks where a new conversation works, with a Workspace
// picked and with a folder, and the line under the title of a conversation
// in a Workspace.
func TestSnapshotThePlacePicker(t *testing.T) {
	size := image.Pt(snapWidth, snapHeight)
	a := spaceSnapApp(Prefs{})
	// Both appearances share the App, so a click would close the panel in the second.
	snapSpaceView(t, "ws-picker", size, a, func(*ui.Tester) { a.spaces.pickOpen.Set(true) })
	a = spaceSnapApp(Prefs{})
	a.workspace.Set(taxesDir)
	snapSpaceView(t, "ws-picker-picked", size, a, nothing)
	a, _ = sampleConversation(t, nil)
	a.spaces.list.Set(contract.WorkspaceList{Workspaces: snapSpaces()})
	a.convs.sessions.learn(func(list []contract.SessionInfo) []contract.SessionInfo {
		list[0].Workspace = taxesDir
		return list
	})
	snapSpaceView(t, "ws-open", size, a, nothing)
}
