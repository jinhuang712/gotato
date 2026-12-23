package window

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

func TestFileReview(t *testing.T) {
	const first = workFolder + "/main.go"
	const second = workFolder + "/doc.go"
	r, k := filesRig(t, timeline.FileChange{Path: workFolder + "/old.go", Deleted: true})
	edit := func(before, after string) {
		k.changeCall(contract.ToolEdit, contract.EditArgs{Path: first, OldText: before, NewText: after},
			map[string]string{contract.MetaPath: first, contract.MetaAdded: "1", contract.MetaRemoved: "1"})
	}
	k.changeCall(contract.ToolWrite, contract.WriteArgs{Path: workFolder + "/config", Content: "whole file"}, map[string]string{contract.MetaPath: workFolder + "/config", contract.MetaAdded: "1"})
	edit("old text", "new text")
	k.changeCall(contract.ToolWrite, contract.WriteArgs{Path: second, Content: "package doc\n"}, map[string]string{contract.MetaPath: second, contract.MetaAdded: "1", contract.MetaCreated: "true"})
	k.rest()
	r.putFiles(placeSidebar, cardSmall)
	k.click("Files card")
	if !r.shows("old text") || !r.shows("new text") || r.shows("package doc") {
		t.Fatalf("first recorded edit: %q", r.tt.Texts())
	}
	edit("new text", "final text")
	k.rest()
	if !r.shows("final text") || !r.shows("old text") {
		t.Fatalf("the next edit did not join the first: %q", r.tt.Texts())
	}
	k.click("doc.go, new")
	r.tt.Resize(760, 650)
	k.rest()
	if !r.shows("package doc") || r.shows("new text") {
		t.Fatalf("lost selection at narrow width: %q", r.tt.Texts())
	}
	k.click("old.go, deleted")
	if !r.shows("No recorded diff for this change") || r.shows("package doc") {
		t.Fatalf("a deletion has no recorded contents: %q", r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEscape)
	k.rest()
	if r.shows("Collapse to card") {
		t.Fatal("Escape did not return to the card")
	}
}

func TestFileMenuReview(t *testing.T) {
	r, k := filesRig(t, workFiles...)
	if err := r.tt.RightClick("old.xlsx, deleted"); err != nil {
		t.Fatal(err)
	}
	k.rest()
	k.click("View diff")
	if r.app.panes.now.Peek().target.item != filepath.Join(workFolder, "old.xlsx") || !r.shows("Compare with HEAD") {
		t.Fatalf("wrong review: %q", r.tt.Texts())
	}
	k.click("Compare with HEAD")
	k.until("a missing local revision", func() bool { return r.shows("No local HEAD comparison available") })
	k.click("Session edits")
	if !r.shows("No recorded diff for this change") {
		t.Fatal(r.tt.Texts())
	}
}

func TestFileReviewWorkingTree(t *testing.T) {
	root := t.TempDir()
	git := testGit(t, root)
	git("init", "-q")
	path := writeVersion(t, root, "task.txt", "before commit\n")
	git("add", "task.txt")
	git("-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-qm", "base")
	writeVersion(t, root, "task.txt", "working copy\n")
	r, k := filesRig(t, timeline.FileChange{Path: path})
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task", Workspace: root}})
	r.app.panes.showInspection(inspectionTarget{card: cardFiles})
	k.rest()
	if !r.shows("No recorded diff for this change") || r.shows("working copy") {
		t.Fatal(r.tt.Texts())
	}
	k.click("Compare with HEAD")
	k.until("the working tree", func() bool { return r.shows("working copy") })
	if !r.shows("before commit") || !r.shows("Working tree vs HEAD") {
		t.Fatal(r.tt.Texts())
	}
	k.click("Session edits")
	if !r.shows("No recorded diff for this change") || r.shows("working copy") {
		t.Fatal(r.tt.Texts())
	}
}

func TestFirstChangeWhileReviewing(t *testing.T) {
	r, k := filesRig(t)
	r.app.panes.showInspection(inspectionTarget{card: cardFiles})
	k.rest()
	const path = workFolder + "/hello.txt"
	k.changeCall(contract.ToolWrite, contract.WriteArgs{Path: path, Content: "hello"}, map[string]string{contract.MetaPath: path, contract.MetaAdded: "1", contract.MetaCreated: "true"})
	k.rest()
	if !r.shows("hello") || r.shows("No files changed") {
		t.Fatal(r.tt.Texts())
	}
}

// reviewed is a conversation that changed and read files, with their page open.
func reviewed(t *testing.T) (*cardRig, *talk) {
	t.Helper()
	r, k := filesRig(t)
	k.reads("notes/ideas.md", "layout.go", "main.go")
	const main = workFolder + "/main.go"
	k.changeCall(contract.ToolEdit, contract.EditArgs{Path: main, OldText: "old text", NewText: "new text"},
		map[string]string{contract.MetaPath: main, contract.MetaAdded: "1", contract.MetaRemoved: "1"})
	k.rest()
	r.app.panes.showInspection(inspectionTarget{card: cardFiles})
	settle(r.tt)
	return r, k
}

// The page leads with the counts of every kind, and lists the changed files over
// those only read. A read file opens and leaves the diff as it is.
func TestTheFilesPageHasTwoGroups(t *testing.T) {
	r, k := reviewed(t)
	var opened []string
	r.app.opener.reveal = func(path string) { opened = append(opened, path) }
	r.saysAll("3 files", "1 changed, 2 read", "+1", "new text")
	main, layout, ideas := r.mustFind("main.go, changed"), r.mustFind("layout.go, code"), r.mustFind("ideas.md, documents")
	if main.Y >= layout.Y || layout.Y >= ideas.Y || layout.H != pageRow {
		t.Errorf("the files stand at %v, %v and %v", main, layout, ideas)
	}
	k.click("layout.go, code")
	if len(opened) != 1 || opened[0] != workFolder+"/layout.go" || !r.shows("new text") {
		t.Errorf("a click on a read file opened %q and left %q", opened, r.tt.Texts())
	}
	if err := r.tt.RightClick("layout.go, code"); err != nil {
		t.Fatal(err)
	}
	k.rest()
	r.saysAll("Copy path", "Reveal in Finder")
	r.saysNone("View diff", "Medium")
}

// The files stand above the diff in a narrow window.
func TestTheFilesPageInANarrowWindow(t *testing.T) {
	r, k := reviewed(t)
	r.tt.Resize(760, 650)
	k.rest()
	if file, diff := r.mustFind("layout.go, code"), r.mustFind("Compare with HEAD"); file.Y+file.H > diff.Y {
		t.Errorf("the file %v does not stand above the diff %v", file, diff)
	}
}

// While no file changed the page lists the files read in one column, each with
// its folder, and takes its two columns with the first change.
func TestTheFilesPageOfReadsAlone(t *testing.T) {
	r, k := filesRig(t)
	k.reads("notes/ideas.md", "layout.go")
	r.app.panes.showInspection(inspectionTarget{card: cardFiles})
	settle(r.tt)
	r.saysAll("2 files", "2 read", "work/notes")
	r.saysNone("Changed", "No files changed", "Compare with HEAD")
	row, folder := r.mustFind("ideas.md, documents"), r.mustFind("work/notes")
	if row.W != columnWidth-2*inspectionPad+2*listPad || folder.X+folder.W != row.X+row.W-listPad {
		t.Errorf("the row %v does not fill the page or end with its folder %v", row, folder)
	}
	k.changeCall(contract.ToolWrite, contract.WriteArgs{Path: workFolder + "/hello.txt", Content: "hello"},
		map[string]string{contract.MetaPath: workFolder + "/hello.txt", contract.MetaAdded: "1", contract.MetaCreated: "true"})
	k.rest()
	r.saysAll("3 files", "Changed", "hello.txt, new", "hello", "Compare with HEAD", "ideas.md, documents")
	r.saysNone("work/notes")
}

// The page of files that were only changed has no heading for those read.
func TestTheFilesPageOfChangesAlone(t *testing.T) {
	r, _ := filesRig(t, workFiles...)
	r.app.panes.showInspection(inspectionTarget{card: cardFiles})
	r.saysAll("5 files", "Changed")
	r.saysNone("Read")
}
