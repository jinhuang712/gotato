package window

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// spaceHeight is how high the window of a test of the view is, so that the
// whole view shows with no scrolling.
const spaceHeight = 1400

// spaceView is a rig on the Workspaces of the tests with the view of one
// showing: the Workspace taxes unless the test names another.
func spaceView(t *testing.T, id string) *rig {
	t.Helper()
	r := spaceSide(t)
	r.daemon.spaces.set(func(f *fakeSpaces) {
		f.skills = map[string][]contract.SkillInfo{taxesDir: {
			{Name: "Tax forms", Description: "Fill in the forms of a year", Layer: "workspace", Path: taxesDir + "/.gotato/skills/forms/SKILL.md"},
			{Name: "Sort receipts", Description: "Sort the receipts by month", Layer: "folder", Path: "/Users/sam/Receipts/.gotato/skills/sort/SKILL.md"},
			{Name: "Everywhere", Description: "A skill of every folder", Layer: "global", Path: "/Users/sam/.config/gotato/skills/all/SKILL.md"},
		}}
	})
	r.app.ToggleSidebar()
	r.tt.Resize(rigWidth, spaceHeight)
	settle(r.tt)
	r.app.spaces.open(id)
	r.until("the view and its skills show", func() bool { return r.shows("Folders") && (id != "taxes" || r.shows("Sort receipts")) })
	return r
}

// showsSpace reports whether the view of the named Workspace id is open.
func (r *rig) showsSpace(id string) bool {
	p := r.app.panes.now.Peek().space
	return p != nil && p.id == id
}

// The view holds the name, the button that starts a conversation, the
// folders with their paths written with a tilde, the rules, the skills of
// the Workspace and of its folders without the global ones, and the way to
// delete it. No file or directory of the Workspace is named.
func TestTheWorkspaceViewHoldsEveryPart(t *testing.T) {
	r := spaceView(t, "taxes")
	for _, want := range []string{"Taxes", "New conversation", "Folders", "Receipts", "~/Receipts", "Downloads", "~/Downloads", "Scans", "/Volumes/Backup/Scans",
		"Not available", "Rules", "Skills", "Tax forms", "Sort receipts", "Delete Workspace"} {
		if !r.shows(want) {
			t.Errorf("the view shows %q, want %q", r.tt.Texts(), want)
		}
	}
	if r.shows("Everywhere") {
		t.Error("the view shows a global skill")
	}
	for _, never := range []string{"workspace.json", "AGENTS.md", taxesDir} {
		if r.shows(never) {
			t.Errorf("the view names %q", never)
		}
	}
	if got := r.app.title(); got != "Workspace" {
		t.Errorf("the title is %q", got)
	}
	if r.app.panes.shown() != paneWorkspace {
		t.Errorf("the pane is %v", r.app.panes.shown())
	}
	if r.shows("Not available") != r.shows("Scans") {
		t.Error("the missing folder is not told apart")
	}
}

// A Workspace with nothing says what to do in each part, and what could not
// be read stands under its name.
func TestAnEmptyWorkspaceSaysWhatToDo(t *testing.T) {
	r := spaceSide(t)
	r.app.ToggleSidebar()
	r.daemon.spaces.set(func(f *fakeSpaces) {
		f.list[0].Problems = []contract.Problem{{Path: f.list[0].Dir + "/workspace.json", Why: "invalid character"}}
	})
	r.app.spaces.list.reload()
	r.app.spaces.open("boat")
	r.until("the view shows", func() bool { return r.shows("Folders") && r.shows("workspace.json: invalid character") })
	for _, want := range []string{"No folders yet. Add the ones this work is in.", "No skills yet. Ask for one in a conversation here."} {
		if !r.shows(want) {
			t.Errorf("the view shows %q, want %q", r.tt.Texts(), want)
		}
	}
	texts := r.tt.Texts()
	name, problem := slices.Index(texts, "Boat"), slices.Index(texts, "workspace.json: invalid character.")
	if name < 0 || problem != name+2 || texts[name+1] != "Close" {
		t.Errorf("the view shows %q, want the problem right after the name and its close button", texts)
	}
	if got := r.rulesArea().Placeholder; got != "What should every conversation here know or do?" {
		t.Errorf("the rules show the placeholder %q", got)
	}
}

// Escape, a conversation, New conversation, Settings and the Context view
// close the Workspace view.
func TestEveryWayOutClosesTheWorkspaceView(t *testing.T) {
	ways := map[string]func(r *rig){
		"Escape":           func(r *rig) { r.tt.Key(0, ui.KeyEscape) },
		"Close":            func(r *rig) { _ = r.tt.Click("Close") },
		"a conversation":   func(r *rig) { r.app.open("s2") },
		"New conversation": func(r *rig) { r.app.NewConversation() },
		"Settings":         func(r *rig) { r.app.ToggleSettings() },
		"Context":          func(r *rig) { r.app.open("s2"); r.app.spaces.open("taxes"); r.app.ToggleContext() },
	}
	for name, way := range ways {
		r := spaceView(t, "taxes")
		way(r)
		settle(r.tt)
		if r.app.panes.shown() == paneWorkspace {
			t.Errorf("%s left the view open", name)
		}
	}
}

// A Workspace that goes away in the Daemon's list closes its view.
func TestAWorkspaceThatIsGoneClosesItsView(t *testing.T) {
	r := spaceView(t, "taxes")
	r.daemon.spaces.set(func(f *fakeSpaces) { f.list = f.list[:2] })
	r.app.spaces.list.reload()
	r.until("the view closes", func() bool { return r.app.panes.shown() != paneWorkspace })
}

// The New conversation button starts a conversation that works in the
// Workspace.
func TestNewConversationInTheWorkspace(t *testing.T) {
	r := spaceView(t, "taxes")
	if err := r.tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if r.app.panes.shown() == paneWorkspace || r.app.workspace.Peek() != taxesDir {
		t.Errorf("the view shows %v and the new conversation works in %q", r.app.panes.shown() == paneWorkspace, r.app.workspace.Peek())
	}
}

// A click on the name edits it in place: Enter keeps it, Escape takes it
// back, a blank name is not saved, and leaving the field keeps it.
func TestRenamingAWorkspace(t *testing.T) {
	r := spaceView(t, "taxes")
	edit := func(from, text string, end func()) {
		t.Helper()
		if err := r.tt.Click(from); err != nil {
			t.Fatal(err)
		}
		settle(r.tt)
		r.tt.Key(ui.Cmd, ui.KeyA)
		r.tt.Type(text)
		end()
		settle(r.tt)
	}
	edit("Taxes", "Income tax", func() { r.tt.Key(0, ui.KeyEscape) })
	if got := r.daemon.spaces.sent(); len(got) != 0 || r.app.panes.shown() != paneWorkspace || !r.shows("Taxes") {
		t.Fatalf("Escape sent %v and left %q", got, r.tt.Texts())
	}
	edit("Taxes", "   ", func() { r.tt.Key(0, ui.KeyEnter) })
	if got := r.daemon.spaces.sent(); len(got) != 0 {
		t.Fatalf("a blank name was sent: %v", got)
	}
	edit("Taxes", "Income tax", func() { r.tt.Key(0, ui.KeyEnter) })
	r.until("the name changes", func() bool { return len(r.daemon.spaces.sent()) > 0 && r.shows("Income tax") })
	got := r.daemon.spaces.sent()
	if len(got) != 1 || got[0].change.Name == nil || *got[0].change.Name != "Income tax" || got[0].change.AddFolder != "" || got[0].change.RemoveFolder != "" || got[0].change.Rules != nil {
		t.Fatalf("Enter sent %+v", got)
	}
	edit("Income tax", "Taxes", func() { r.tt.Key(0, ui.KeyTab) })
	r.until("the name changes back", func() bool { return len(r.daemon.spaces.sent()) == 2 && r.shows("Taxes") })
}

// A name the Daemon refuses stays unchanged, and its reason is said under
// the name without the Daemon's prefix.
func TestARefusedNameIsSaidBesideTheName(t *testing.T) {
	r := spaceView(t, "taxes")
	r.daemon.spaces.set(func(f *fakeSpaces) { f.refuse = "a Workspace of that name exists" })
	if err := r.tt.Click("Taxes"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	r.tt.Type("Boat")
	r.tt.Key(0, ui.KeyEnter)
	r.until("the reason shows", func() bool { return r.shows("A Workspace of that name exists") })
	if r.shows("workspaces:") {
		t.Errorf("the prefix shows: %q", r.tt.Texts())
	}
	name, _ := r.tt.Find("Taxes")
	why, _ := r.tt.Find("A Workspace of that name exists.")
	if why.Y < name.Y+name.H || why.Y > name.Y+name.H+40 {
		t.Errorf("the reason is at %v, want it under the name at %v", why, name)
	}
}

// The folders are added with the system's dialog and taken off with Remove,
// which send the one folder and touch nothing else.
func TestAddingAndRemovingAFolder(t *testing.T) {
	r := spaceView(t, "taxes")
	if err := r.tt.Click("Add folder…"); err != nil {
		t.Fatal(err)
	}
	r.until("the folder shows and is sent", func() bool { return r.shows("~/Desktop") && len(r.daemon.spaces.sent()) == 1 })
	got := r.daemon.spaces.sent()
	if len(got) != 1 || got[0].change != (contract.ChangeWorkspace{AddFolder: "/Users/sam/Desktop"}) {
		t.Fatalf("Add folder sent %+v", got)
	}
	r.clickBeside("~/Downloads", "Remove")
	r.until("the folder goes and the change is sent", func() bool { return !r.shows("~/Downloads") && len(r.daemon.spaces.sent()) == 2 })
	got = r.daemon.spaces.sent()
	if len(got) != 2 || got[1].change != (contract.ChangeWorkspace{RemoveFolder: "~/Downloads"}) {
		t.Fatalf("Remove sent %+v", got)
	}
}

// A folder that is there offers Reveal in Finder, and a missing one does
// not. Removing the last folder leaves none.
func TestRevealAFolderAndRemoveTheLast(t *testing.T) {
	r := spaceSide(t)
	r.daemon.spaces.set(func(f *fakeSpaces) {
		f.list[2].Folders = []contract.WorkspaceFolder{{Path: "~/Receipts"}, {Path: "/Volumes/Backup/Scans", Missing: true}}
	})
	r.app.spaces.list.reload()
	r.until("the list loads", func() bool { return len(r.app.spaces.list.Peek().Workspaces[2].Folders) == 2 })
	var shown []string
	r.app.opener.reveal = func(path string) { shown = append(shown, path) }
	r.app.spaces.open("taxes")
	r.until("the view shows", func() bool { return r.shows("Folders") })
	if _, ok := r.tt.Find("Reveal in Finder"); !ok {
		t.Fatalf("no row offers Reveal in Finder: %q", r.tt.Texts())
	}
	if all := countText(r.tt.Texts(), "Reveal in Finder"); all != 1 {
		t.Errorf("%d rows offer Reveal in Finder, want the one that is there", all)
	}
	if err := r.tt.Click("Reveal in Finder"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"/Users/sam/Receipts"}; !slices.Equal(shown, want) {
		t.Errorf("Finder showed %q, want %q", shown, want)
	}
	before := len(r.daemon.spaces.sent())
	for left := 2; left > 0; left-- {
		if err := r.tt.Click("Remove"); err != nil {
			t.Fatal(err)
		}
		r.until("a folder goes", func() bool { return countText(r.tt.Texts(), "Remove") < left })
	}
	r.until("no folder is left", func() bool { return r.shows("No folders yet") && len(r.daemon.spaces.sent()) == before+2 })
	last := r.daemon.spaces.sent()
	if f := last[len(last)-1].change.RemoveFolder; f != "/Volumes/Backup/Scans" {
		t.Errorf("the last Remove sent %q, want the last folder", f)
	}
}

// countText counts the texts that are exactly want.
func countText(texts []string, want string) int {
	n := 0
	for _, s := range texts {
		if s == want {
			n++
		}
	}
	return n
}

// Delete takes two steps: the first says what stays and offers Delete and
// Cancel, Cancel goes back, and Delete ends the Workspace and closes the view.
func TestDeletingAWorkspaceTakesTwoSteps(t *testing.T) {
	r := spaceView(t, "taxes")
	if err := r.tt.Click("Delete Workspace"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	for _, want := range []string{"Its folders and conversations stay.", "Delete", "Cancel"} {
		if !r.shows(want) {
			t.Errorf("the second step shows %q, want %q", r.tt.Texts(), want)
		}
	}
	if r.shows("Delete Workspace") || len(r.daemon.spaces.removedList()) != 0 {
		t.Fatal("the first click deleted or kept its button")
	}
	if err := r.tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if !r.shows("Delete Workspace") || r.shows("Its folders and conversations stay.") {
		t.Fatalf("Cancel left %q", r.tt.Texts())
	}
	if err := r.tt.Click("Delete Workspace"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if err := r.tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	r.until("the view closes", func() bool { return r.app.panes.shown() != paneWorkspace })
	if got := r.daemon.spaces.removedList(); !slices.Equal(got, []string{"taxes"}) {
		t.Errorf("removed %q", got)
	}
	r.until("the Workspace leaves the sidebar", func() bool {
		return !slices.Contains(r.sideOrder(), "Taxes")
	})
	// Its conversations stand under a plain folder, named by the directory.
	r.app.ToggleSidebar()
	settle(r.tt)
	if got := r.sideOrder(); !slices.Contains(got, "taxes") || !slices.Contains(got, "Sort the receipts") {
		t.Errorf("the sidebar shows %q, want the conversations under a folder", got)
	}
}

// The Daemon's refusal of a delete is said beside the buttons.
func TestARefusedDeleteIsSaid(t *testing.T) {
	r := spaceView(t, "taxes")
	r.daemon.spaces.set(func(f *fakeSpaces) { f.refuse = "the Workspace is in use" })
	_ = r.tt.Click("Delete Workspace")
	settle(r.tt)
	_ = r.tt.Click("Delete")
	r.until("the reason shows", func() bool { return r.shows("The Workspace is in use") })
	if r.app.panes.shown() != paneWorkspace {
		t.Error("the view closed")
	}
}

// rulesArea is the text area of the rules.
func (r *rig) rulesArea() ui.AccessInfo {
	r.t.Helper()
	for _, a := range r.tt.AccessAll() {
		if a.Placeholder != "" && a.Multiline {
			return a
		}
	}
	r.t.Fatalf("the window shows no rules field: %q", r.tt.Texts())
	return ui.AccessInfo{}
}

// clickBeside clicks the button labeled label that stands in the line of the
// text, as a person does with the one on a row under the pointer.
func (r *rig) clickBeside(text, label string) {
	r.t.Helper()
	at, ok := r.tt.Find(text)
	if !ok {
		r.t.Fatalf("the window shows no %q: %q", text, r.tt.Texts())
	}
	if err := r.tt.Hover(text); err != nil {
		r.t.Fatal(err)
	}
	for _, a := range r.tt.AccessAll() {
		if a.Name == label && a.Bounds.Y < at.Y+at.H && a.Bounds.Y+a.Bounds.H > at.Y {
			r.tt.ClickAt(ui.Point{X: a.Bounds.X + a.Bounds.W/2, Y: a.Bounds.Y + a.Bounds.H/2})
			return
		}
	}
	r.t.Fatalf("no %q stands beside %q", label, text)
}

// What the person types after a view closes goes into the composer, whichever
// view it was and whatever had the focus in it.
func TestTheComposerHasTheFocusOnceAViewCloses(t *testing.T) {
	typed := func(what string, r *rig) {
		t.Helper()
		settle(r.tt)
		r.tt.Type("Hello")
		settle(r.tt)
		if got := r.app.draft.Peek(); got != "Hello" {
			t.Errorf("%s, the composer holds %q, want what was typed", what, got)
		}
	}
	r := spaceView(t, "taxes")
	r.typeRules("Answer in Danish.")
	if err := r.tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	typed("after a new conversation from the rules", r)
	r = spaceView(t, "taxes")
	r.tt.Key(0, ui.KeyEscape)
	typed("after Escape in a Workspace", r)
	r = sampledRig(t)
	r.app.ToggleContext()
	settle(r.tt)
	r.tt.Key(0, ui.KeyEscape)
	typed("after Escape in Context", r)
	r = sampledRig(t)
	r.app.ToggleSettings()
	settle(r.tt)
	r.app.ToggleSettings()
	typed("after Settings", r)
}

// Two folders taken off in a row both go, though the Daemon has not answered
// the first change when the second is made.
func TestTwoFoldersRemovedInARow(t *testing.T) {
	r := spaceView(t, "taxes")
	r.app.spaces.open("boat")
	r.daemon.spaces.set(func(f *fakeSpaces) {
		f.list[0].Folders = []contract.WorkspaceFolder{{Path: "/a/A1"}, {Path: "/b/B2"}, {Path: "/c/C3"}}
	})
	r.app.spaces.list.reload()
	r.until("the folders show", func() bool { return r.shows("C3") })
	let := r.daemon.spaces.held()
	r.clickBeside("/a/A1", "Remove")
	r.until("the first change goes", func() bool { return len(r.daemon.spaces.sent()) == 1 })
	if r.shows("A1") {
		t.Error("the folder stays until the Daemon answers")
	}
	r.clickBeside("/b/B2", "Remove")
	let()
	r.until("the second change goes", func() bool { return len(r.daemon.spaces.sent()) == 2 })
	r.until("the first folder stays gone", func() bool { return !r.shows("A1") && !r.shows("B2") && r.shows("C3") })
	if got := r.daemon.spaces.sent()[1].change.RemoveFolder; got != "/b/B2" {
		t.Errorf("the second change takes %q away", got)
	}
}
