package window

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// Leading marks label the attachments, not the start of the first word.
// A literal mark in code, on the other hand, has no link of its own.
func TestFilesAboveTheSentence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "guide.md")
	file := contract.Attachment{Label: "File #1", Path: path}
	for _, c := range []struct {
		raw, body string
		count     int
	}{
		{"[File #1]Read this", "Read this", 1},
		{"Read [File #1] now", "Read [File #1] now", 0},
		{"Use\n```\n[File #1]\n```", "Use\n```\n[File #1]\n```", 1},
		{"[File #1]", "", 1},
	} {
		item := &timeline.Item{Text: c.raw, Files: []contract.Attachment{file}}
		body, show := sentContents(item, handedOf(item))
		if item.Text != c.raw || body.Text != c.body || len(show) != c.count {
			t.Fatalf("for %q got %q and %d separate files", c.raw, body.Text, len(show))
		}
	}
}

// A menu request can arrive twice before the first tile is mounted.
func TestFollowUpBeforeTheNextFrame(t *testing.T) {
	r := newRig(t)
	r.tt.Type("Check this")
	f := handed{Path: t.TempDir()}
	r.app.handing.addFile(f)
	r.app.handing.addFile(f)
	if got := r.tiles(); len(got) != 1 || r.app.draft.words.Peek() != "Check this" {
		t.Fatalf("files %v, draft %q", got, r.app.draft.words.Peek())
	}
}

// Two files of one name show the folder that tells them apart, for as long as both
// are attached. Neither tile is made again, and each still goes to its own file.
func TestTrayTellsFilesOfOneNameApart(t *testing.T) {
	r := newDraftRig(t, "", []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}})
	dir := referenceFolder(t, "before/cover.png", "after/cover.png")
	r.app.open("s1")
	r.until("s1 is read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
	add := func(name string) { r.app.addToFollowUp(handed{Path: filepath.Join(dir, name)}) }
	tile := func(label, name string) ui.AccessInfo {
		t.Helper()
		settle(r.tt)
		info, ok := r.tt.AccessNamed(label + ", " + name)
		if !ok || !r.tt.HasExactText(name) {
			t.Fatalf("no tile %s, %s in %q", label, name, r.tt.Texts())
		}
		return info
	}
	add("before/cover.png")
	first := tile("Image 1", "cover.png")
	r.pasteImage(pngOf(t, 4, 4, teal))
	add("after/cover.png")
	both := func() {
		t.Helper()
		tile("Image 1", "before/cover.png")
		tile("Image 3", "after/cover.png")
		if _, ok := r.tt.AccessNamed("Image 2, pasted"); !ok || !r.tt.HasExactText("Image 2") {
			t.Fatalf("the pasted image lost its label: %q", r.tt.Texts())
		}
	}
	both()
	if now := tile("Image 1", "before/cover.png"); now.ID != first.ID {
		t.Error("the first tile was made again")
	}
	add("before/cover.png")
	if len(r.tiles()) != 3 || !r.app.handing.tiles["Image #1"].Focused() {
		t.Error("the same file again does not lead to its tile")
	}
	r.wantDraft("[Image #1] [Image #2] [Image #3]")

	previewed := ""
	r.app.handing.previewFile = func(f handed, _ lineRange) { previewed = f.Path }
	for label, name := range map[string]string{"Image 1": "before/cover.png", "Image 3": "after/cover.png"} {
		if got := tile(label, name).Description; got != "" || !r.tt.HasExactText(name) {
			t.Errorf("%s shows whole: %v, and its tooltip says %q again", name, r.tt.HasExactText(name), got)
		}
		r.choose(label+", "+name, "Copy path")
		if err := r.tt.Click(label + ", " + name); err != nil {
			t.Fatal(err)
		}
		if path := filepath.Join(dir, name); r.tt.Clipboard() != path || previewed != path {
			t.Errorf("%s copies %q and previews %q", name, r.tt.Clipboard(), previewed)
		}
	}

	if err := r.tt.Click("Remove Image 3"); err != nil {
		t.Fatal(err)
	}
	if now := tile("Image 1", "cover.png"); now.ID != first.ID {
		t.Error("the tile that stayed was made again")
	}
	if err := r.tt.Click("Undo"); err != nil {
		t.Fatal(err)
	}
	both()

	r.app.open("s2")
	r.until("s2 is read", func() bool { return r.app.convs.byID["s2"].read.Peek() })
	add("after/cover.png")
	tile("Image 1", "cover.png")
	r.app.open("s1")
	both()
}

// On a failed local read the reply retains its caption and offers another
// attempt. The new bitmap, including its proportions, replaces the failure.
func TestReloadAPictureInAReply(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "draft.png")
	if err := os.WriteFile(path, []byte("incomplete"), 0o600); err != nil {
		t.Fatal(err)
	}
	k := newReferenceTalk(t, dir)
	k.asks("Check this.")
	k.says("![Draft](draft.png)", 0)
	k.until("the retry action", func() bool { return k.tt.HasExactText("Reload") })
	if err := os.WriteFile(path, pngOf(t, 120, 80, rust), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := k.tt.Click("Reload"); err != nil {
		t.Fatal(err)
	}
	k.until("the new dimensions", func() bool {
		info, ok := k.tt.AccessByRole(ui.RoleButton, "draft.png")
		return ok && info.Bounds.W == 120 && info.Bounds.H == 80
	})
	if !k.tt.HasExactText("Draft") || k.tt.HasExactText("Reload") {
		t.Fatalf("after reload: %q", k.tt.Texts())
	}
}

func TestFindIgnoresTheAttachmentStrip(t *testing.T) {
	item := &timeline.Item{Kind: timeline.ItemUser, Text: "[Image #1]\n\nThe image is blurry", Files: []contract.Attachment{{Label: "Image #1", Path: "/test/image.png"}}}
	if got := newFindTexts().text(item, detailDefault); got != "The image is blurry" {
		t.Fatalf("searched %q", got)
	}
}

func TestReferencesBeforeTheFirstMove(t *testing.T) {
	dir := referenceFolder(t, "guide.md")
	other := referenceFolder(t, "guide.md")
	k := newReferenceTalk(t, dir)
	k.asks("Check this")
	k.told(contract.LetterWorkspaceContext, worksIn(dir))
	k.answers("Open [guide](guide.md)")
	k.asks("Now check again")
	k.told(contract.LetterWorkspaceContext, worksIn(other))
	k.answers("Compare both")
	k.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task", Workspace: other}})
	cv := k.app.convs.byID["s1"]
	for _, it := range cv.shown().Items {
		if it.Kind == timeline.ItemReply {
			got := k.app.handing.knownAt(cv, it)
			if got.folder != dir {
				t.Fatalf("the first reply had folder %q, want %q", got.folder, dir)
			}
			return
		}
	}
	t.Fatal("the first reply is absent")
}
