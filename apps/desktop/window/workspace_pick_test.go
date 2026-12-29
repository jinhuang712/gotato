package window

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// pickRig is a rig on a new conversation, with the sidebar hidden so that
// the words of the panel stand alone.
func pickRig(t *testing.T) *rig {
	t.Helper()
	r := spaceSide(t)
	r.app.ToggleSidebar()
	r.app.startNew()
	settle(r.tt)
	return r
}

// openPicker opens the panel under the composer by a click on its button,
// which names the place the conversation works in now.
func (r *rig) openPicker(button string) {
	r.t.Helper()
	if err := r.tt.Click(button); err != nil {
		r.t.Fatal(err)
	}
	settle(r.tt)
}

// The panel lists the named Workspaces, the plain folders that
// conversations worked in with their paths, no folder, and the two ways to
// choose one's own; the button names the Workspace once one is picked.
func TestThePickerListsWorkspacesAndFolders(t *testing.T) {
	r := pickRig(t)
	r.openPicker(noFolder)
	texts := r.tt.Texts()
	want := []string{"Boat", "Garden", "Taxes", "beta", "~/beta", "alpha", "~/alpha", noFolder, "Choose folder…", "New Workspace…"}
	at := slices.Index(texts, "Boat")
	if at < 0 || !slices.Equal(texts[at:], want) {
		t.Fatalf("the panel shows %q, want %q", texts, want)
	}
	if !r.tt.Focused(noFolder) {
		t.Error("the row of the folder in use does not have the focus")
	}
	if err := r.tt.Click("Taxes"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if got := r.app.workspace.Peek(); got != taxesDir {
		t.Fatalf("the conversation works in %q, want %q", got, taxesDir)
	}
	if r.shows("Garden") {
		t.Error("the panel stayed open")
	}
	if got := r.app.folder(); got != "Taxes" {
		t.Errorf("the button says %q", got)
	}
	if !r.typing() {
		t.Error("the focus did not go back to the composer")
	}
	r.say("Sort the receipts", 0)
	r.pump("the Session is made", func() bool { return r.daemon.count(func() int { return len(r.daemon.created) }) > 0 })
	r.daemon.mu.Lock()
	made := r.daemon.created[0].Workspace
	r.daemon.mu.Unlock()
	if made != taxesDir {
		t.Errorf("the Session was made in %q, want %q", made, taxesDir)
	}
}

// The arrow keys move through the panel, Enter picks, and Escape closes it
// and hands the focus back to the composer.
func TestThePickerTakesTheKeys(t *testing.T) {
	r := pickRig(t)
	r.app.workspace.Set(r.app.cfg.Home)
	settle(r.tt)
	r.openPicker("~")
	r.tt.Key(0, ui.KeyDown)
	r.tt.Key(0, ui.KeyDown)
	r.tt.Key(0, ui.KeyEnter)
	settle(r.tt)
	if got := r.app.workspace.Peek(); got != alphaDir {
		t.Fatalf("two arrows down and Enter picked %q, want %q", got, alphaDir)
	}
	r.openPicker("~/alpha")
	r.tt.Key(0, ui.KeyUp)
	r.tt.Key(0, ui.KeyEnter)
	settle(r.tt)
	if got := r.app.workspace.Peek(); got != betaDir {
		t.Fatalf("an arrow up and Enter picked %q, want %q", got, betaDir)
	}
	r.openPicker("~/beta")
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	if r.shows("Garden") || !r.typing() {
		t.Errorf("Escape left the panel open or took the focus from the composer: %q", r.tt.Texts())
	}
	if got := r.app.workspace.Peek(); got != betaDir {
		t.Errorf("Escape picked %q", got)
	}
}

// Choose folder opens the system's dialog, and a folder picked there is the
// place of the conversation.
func TestChooseFolderOpensTheDialog(t *testing.T) {
	r := pickRig(t)
	var from []string
	r.app.cfg.PickFolder = func(dir string) (string, bool) {
		from = append(from, dir)
		return "/Users/sam/Other", true
	}
	r.tt.Frame()
	r.openPicker(noFolder)
	if err := r.tt.Click("Choose folder…"); err != nil {
		t.Fatal(err)
	}
	r.until("the folder is picked", func() bool { return r.app.workspace.Peek() == "/Users/sam/Other" })
	if !slices.Equal(from, []string{"/Users/sam"}) {
		t.Errorf("the dialog started at %q", from)
	}
	r.openPicker("~/Other")
	if !r.shows("~/Other") || !r.tt.Focused("Other") {
		t.Errorf("the panel does not offer the folder just picked, with the focus: %q", r.tt.Texts())
	}
}

// Of the plain folders conversations worked in, the panel lists the last 5.
func TestThePickerListsThe5LastFolders(t *testing.T) {
	var many []contract.SessionInfo
	for i := range 8 {
		many = append(many, contract.SessionInfo{
			ID: fmt.Sprint("m", i), Title: fmt.Sprint("Talk ", i), Workspace: fmt.Sprint("/Users/sam/dir", i),
			UpdatedAt: fixedNow.Add(-time.Duration(i) * time.Hour),
		})
	}
	r := newRigSpaces(t, many, spaceSpaces())
	r.app.ToggleSidebar()
	settle(r.tt)
	r.openPicker(noFolder)
	var folders []string
	for _, w := range r.tt.Texts() {
		if len(w) > 3 && w[:3] == "dir" {
			folders = append(folders, w)
		}
	}
	if want := []string{"dir0", "dir1", "dir2", "dir3", "dir4"}; !slices.Equal(folders, want) {
		t.Errorf("the panel lists %q, want %q", folders, want)
	}
}

// New Workspace opens the view of one that is not made: the name empty with
// the focus, the folder picked before, and Create off while the name is
// blank. Nothing is written until Create, Enter in the name presses it, and
// the view then shows the Workspace.
func TestMakingAWorkspace(t *testing.T) {
	r := pickRig(t)
	r.app.workspace.Set("/Users/sam/Receipts")
	r.tt.Frame()
	r.openPicker("~/Receipts")
	if err := r.tt.Click("New Workspace…"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if got := r.app.panes.now.Peek().space; got == nil || got.id != "" {
		t.Fatalf("the view shows %+v", got)
	}
	if !r.tt.Focused("Name") {
		t.Error("the name field has no focus")
	}
	for _, want := range []string{"Folders", "Receipts", "~/Receipts", "Create"} {
		if !r.shows(want) {
			t.Errorf("the view shows %q, want %q", r.tt.Texts(), want)
		}
	}
	for _, never := range []string{"Rules", "Skills", "Delete Workspace", "New conversation"} {
		if r.shows(never) {
			t.Errorf("the draft shows %q", never)
		}
	}
	create, ok := r.tt.AccessNamed("Create")
	if !ok || !create.Disabled {
		t.Errorf("Create is %+v, want it off while the name is blank", create)
	}
	r.tt.Type("   ")
	if err := r.tt.Click("Create"); err == nil && len(r.daemon.spaces.madeList()) > 0 {
		t.Fatal("a blank name was created")
	}
	if err := r.tt.Focus("Name"); err != nil {
		t.Fatal(err)
	}
	r.tt.Key(ui.Cmd, ui.KeyA)
	r.tt.Type("Passport")
	if create, _ := r.tt.AccessNamed("Create"); create.Disabled {
		t.Error("Create stays off with a name")
	}
	if len(r.daemon.spaces.madeList()) != 0 {
		t.Fatalf("something was written before Create: %+v", r.daemon.spaces.madeList())
	}
	r.tt.Key(0, ui.KeyEnter)
	r.until("the Workspace shows", func() bool { return r.showsSpace("passport") })
	want := []contract.NewWorkspace{{Name: "   Passport", Folders: []string{"/Users/sam/Receipts"}}}
	if got := r.daemon.spaces.madeList(); len(got) != 1 || got[0].Name != "Passport" || !slices.Equal(got[0].Folders, want[0].Folders) {
		t.Errorf("the Daemon was asked for %+v", got)
	}
	if !r.shows("Rules") || !r.shows("Delete Workspace") {
		t.Errorf("the view of the new Workspace shows %q", r.tt.Texts())
	}
	if w, _ := r.app.spaces.byID("passport"); r.app.workspace.Peek() != w.Dir {
		t.Errorf("the next conversation works in %q, want the new Workspace", r.app.workspace.Peek())
	}
}

// The folder picked before is left out of the draft when it is the home
// folder, or a Workspace; the button Create makes it too, and leaving the
// view drops the draft.
func TestTheDraftOfAWorkspace(t *testing.T) {
	r := pickRig(t)
	r.app.workspace.Set(r.app.cfg.Home)
	r.app.spaces.openNew()
	settle(r.tt)
	if !r.shows("No folders yet") {
		t.Errorf("the draft with the home folder picked shows %q", r.tt.Texts())
	}
	r.tt.Type("Dropped")
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	if r.app.panes.shown() == paneWorkspace || len(r.daemon.spaces.madeList()) != 0 {
		t.Fatalf("Escape left the view or wrote: %v %+v", r.app.panes.shown() == paneWorkspace, r.daemon.spaces.madeList())
	}
	r.app.workspace.Set(taxesDir)
	r.app.spaces.openNew()
	settle(r.tt)
	if !r.shows("No folders yet") || r.shows("Dropped") {
		t.Errorf("a new draft shows %q", r.tt.Texts())
	}
	r.tt.Type("Gone")
	if err := r.tt.Click("Create"); err != nil {
		t.Fatal(err)
	}
	r.until("the Workspace shows", func() bool { return r.showsSpace("gone") })
}

// A refusal of Create is said beside the button, and the draft stays.
func TestARefusedCreateIsSaid(t *testing.T) {
	r := pickRig(t)
	r.daemon.spaces.set(func(f *fakeSpaces) { f.refuse = "a Workspace of that name exists" })
	r.app.spaces.openNew()
	settle(r.tt)
	r.tt.Type("Boat")
	r.tt.Key(0, ui.KeyEnter)
	r.until("the reason shows", func() bool { return r.shows("A Workspace of that name exists") })
	if got := r.app.panes.now.Peek().space; got == nil || got.id != "" {
		t.Errorf("the view shows %+v", got)
	}
}

// The line under the title of a conversation in a Workspace shows its icon and
// its name, and the panel it opens has the way to the Workspace view.
func TestTheHeaderLineOfAWorkspace(t *testing.T) {
	r := spaceSide(t)
	r.app.open("t1")
	r.app.ToggleSidebar()
	settle(r.tt)
	title, _ := r.tt.Find("Sort the receipts")
	line, ok := r.tt.Find("Taxes")
	if !ok || line.Y < title.Y+title.H || line.Y+line.H > headerHeight {
		t.Fatalf("the line is at %v, %v, want it in the header under the title at %v", line, ok, title)
	}
	if r.shows("~/.config/gotato/workspaces/taxes") || r.shows(taxesDir) {
		t.Errorf("the line shows the directory of the Workspace: %q", r.tt.Texts())
	}
	r.press("Taxes")
	r.press("Open Workspace")
	if !r.showsSpace("taxes") {
		t.Errorf("a click opened %+v", r.app.panes.now.Peek().space)
	}
}

// A file of a conversation in a Workspace is written from the name of the
// bound folder that holds it; one outside every folder is written whole, and
// one in a plain folder as it was.
func TestAFilesFolderInAWorkspace(t *testing.T) {
	r := spaceSide(t)
	r.app.open("t1")
	for path, want := range map[string]string{
		"/Users/sam/Receipts/2025/a.pdf": "Receipts/2025",
		"/Users/sam/Downloads/b.pdf":     "Downloads",
		"/Users/sam/Receipts/c.pdf":      "Receipts",
		"/Volumes/Backup/Scans/d.pdf":    "Scans",
		"/Users/sam/Documents/e.pdf":     "~/Documents",
		"/tmp/f.pdf":                     "/tmp",
	} {
		if got := r.app.files.folderOf(path); got != want {
			t.Errorf("the folder of %s is %q, want %q", path, got, want)
		}
	}
	r.app.open("s1")
	if got := r.app.files.folderOf("/Users/sam/alpha/src/a.go"); got != "alpha/src" {
		t.Errorf("the folder of a file in a plain folder is %q", got)
	}
}

// A Workspace made late is the place of the new conversation it was made for,
// and of no other that the person began meanwhile.
func TestAWorkspaceMadeLateIsNoPlaceOfAnother(t *testing.T) {
	r := pickRig(t)
	let := r.daemon.spaces.held()
	r.app.spaces.openNew()
	settle(r.tt)
	r.tt.Type("Passport")
	r.tt.Key(0, ui.KeyEnter)
	r.app.startNewIn("/work/alpha")
	let()
	r.until("the Workspace is listed", func() bool { _, ok := r.app.spaces.byID("passport"); return ok })
	if got := r.app.workspace.Peek(); got != "/work/alpha" {
		t.Errorf("the new conversation is to work in %q", got)
	}
}

// More Workspaces than the window has room for scroll inside the panel, whose
// last row is a key away.
func TestThePickerScrollsInsideTheWindow(t *testing.T) {
	var many []contract.WorkspaceInfo
	for i := range 30 {
		many = append(many, contract.WorkspaceInfo{ID: fmt.Sprint("w", i), Name: fmt.Sprint("Space ", i), Dir: fmt.Sprint("/Users/sam/space", i)})
	}
	r := newRigSpaces(t, nil, many)
	r.app.ToggleSidebar()
	settle(r.tt)
	r.openPicker(noFolder)
	r.tt.Key(0, ui.KeyHome)
	settle(r.tt)
	if at := findIn(t, r.tt, "Space 0"); at.Y < 0 || at.Y+at.H > rigHeight {
		t.Errorf("the first Workspace stands at %v, outside the window", at)
	}
	r.tt.Key(0, ui.KeyEnd)
	settle(r.tt)
	if at := findIn(t, r.tt, "New Workspace…"); at.Y < 0 || at.Y+at.H > rigHeight {
		t.Errorf("the last row stands at %v, outside the window", at)
	}
}
