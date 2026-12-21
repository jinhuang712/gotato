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
		k.changeCall(contract.ToolEdit, contract.EditArgs{Path: first, OldText: before, NewText: after}, map[string]string{contract.MetaPath: first, contract.MetaAdded: "1", contract.MetaRemoved: "1"})
	}
	k.changeCall(contract.ToolWrite, contract.WriteArgs{Path: workFolder + "/config", Content: "whole file"}, map[string]string{contract.MetaPath: workFolder + "/config", contract.MetaAdded: "1"})
	edit("old text", "new text")
	k.changeCall(contract.ToolWrite, contract.WriteArgs{Path: second, Content: "package doc\n"}, map[string]string{contract.MetaPath: second, contract.MetaAdded: "1", contract.MetaCreated: "true"})
	k.rest()
	r.putFiles(placeSidebar, cardSmall)
	k.click("Changed files card")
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
	if r.app.inspection.Peek().item != filepath.Join(workFolder, "old.xlsx") || !r.shows("Compare with HEAD") {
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
	r.app.sessions.Set([]contract.SessionInfo{{ID: "s1", Title: "A task", Workspace: root}})
	r.app.openInspection(inspectionTarget{card: cardChanged})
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
	r.app.openInspection(inspectionTarget{card: cardChanged})
	k.rest()
	const path = workFolder + "/hello.txt"
	k.changeCall(contract.ToolWrite, contract.WriteArgs{Path: path, Content: "hello"}, map[string]string{contract.MetaPath: path, contract.MetaAdded: "1", contract.MetaCreated: "true"})
	k.rest()
	if !r.shows("hello") || r.shows("No files changed") {
		t.Fatal(r.tt.Texts())
	}
}
