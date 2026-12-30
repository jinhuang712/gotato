package window

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// Check the pixels in the conversation, not just the cache entry. The first
// pass reopens a missing image and the second reads it from a cold cache.
func TestSentPictureCanReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "proof.png")
	f := contract.Attachment{Label: "Image #1", Path: path, Note: "PNG image, 160×80 pixels"}
	for _, retry := range []bool{true, false} {
		r := newRig(t)
		r.running()
		initialKey := keyOf(f)
		r.feed(committed("[Image #1]", f))
		if retry {
			r.until("the failed picture offers a retry", func() bool { return r.shows("Reload") })
			if !r.shows("proof.png") {
				t.Fatal("the failed picture lost its name")
			}
			if err := os.WriteFile(path, pngOf(t, 160, 80, teal), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := r.tt.Click("Reload"); err != nil {
				t.Fatal(err)
			}
		}
		r.until("the picture is loaded", func() bool {
			held := r.app.thumbs.made[initialKey]
			return held != nil && held.source.Peek() != nil
		})
		b, ok := r.tt.AccessNamed("Image 1, proof.png")
		pos := b.Bounds.Center()
		if !ok || r.tt.Image().RGBAAt(int(pos.X), int(pos.Y)) != teal {
			t.Fatalf("missing picture at %v", b.Bounds)
		}
		if r.shows("Reload") || r.shows("[Image #1]") {
			t.Fatalf("stale message %q", r.tt.Texts())
		}
	}
}

// The files of one message that share a name show the folders that differ, both
// those above the sentence and beside one that the sentence names.
func TestSentFilesOfOneNameShowTheirFolders(t *testing.T) {
	r := newRig(t)
	r.running()
	dir := referenceFolder(t, "old/a/plan.md", "new/a/plan.md", "before/cover.png", "after/cover.png", "alone.png")
	var files []contract.Attachment
	for i, name := range []string{"before/cover.png", "after/cover.png", "alone.png", "old/a/plan.md", "new/a/plan.md"} {
		path := filepath.Join(dir, name)
		files = append(files, contract.Attachment{Label: contract.LabelOf(kindOf(path), i+1), Path: path})
	}
	r.feed(committed("[Image #1] [Image #2] [Image #3] [File #4] Match [File #5] with [Image #2] today.", files...))
	settle(r.tt)
	for _, name := range []string{"Image 1, before/cover.png", "Image 2, after/cover.png", "Image 3, alone.png", "File 4, old/a/plan.md"} {
		if _, ok := r.tt.AccessNamed(name); !ok {
			t.Errorf("the message has no %q: %q", name, r.tt.Texts())
		}
	}
	if !r.tt.HasExactText("old/a/plan.md") || !r.shows("new/a/plan.md with") || !r.shows("after/cover.png today.") {
		t.Errorf("the message says %q", r.tt.Texts())
	}
}

func TestDraftAttachmentsNameAndUndo(t *testing.T) {
	r := newRig(t)
	path := filepath.Join(t.TempDir(), "release.md")
	r.tt.Type("check")
	r.app.handing.handPaths([]string{path})
	settle(r.tt)
	if _, ok := r.tt.Find("release.md"); !ok {
		t.Fatal("attachment name is not visible")
	}
	button, ok := r.tt.AccessNamed("File 1, release.md")
	if !ok || button.Bounds.H > 42 {
		t.Fatalf("expected compact attachment, got %v", button.Bounds)
	}
	if err := r.tt.Click("Remove File 1"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	r.wantDraft("check")
	r.tt.Command("undo")
	if files := r.tiles(); len(files) != 1 {
		t.Fatalf("undo left %v", files)
	}
	r.wantDraft("check [File #1]")
}

func TestAddToFollowUpKeepsTheDraft(t *testing.T) {
	r := newRig(t)
	path := filepath.Join(t.TempDir(), "release.md")
	if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := handed{Label: "File #10", Path: path}
	r.tt.Type("Keep this text")
	r.app.draft.field.SetTextSelection(5, 9)
	r.app.addToFollowUp(f)
	settle(r.tt)
	if start, end := r.app.draft.field.TextSelection(); start != 5 || end != 9 {
		t.Fatalf("selection %d..%d", start, end)
	}
	r.app.addToFollowUp(f)
	if files := r.tiles(); len(files) != 1 || !r.app.handing.tiles[files[0]].Focused() {
		t.Fatalf("second request should locate the original attachment, got %v", files)
	}
	r.wantDraft("[File #1]Keep this text")
	if r.app.draft.words.Peek() != "Keep this text" {
		t.Fatal("follow-up changed editor text")
	}
	if len(r.daemon.prompts) > 0 {
		t.Fatal("added file was sent")
	}
	if err := r.tt.Click("Remove File 1"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	r.wantDraft("Keep this text")
	r.tt.Key(ui.Cmd, ui.KeyZ)
	settle(r.tt)
	r.wantDraft("[File #1]Keep this text")
}

// A wide picture keeps its whole surface on a narrow screen. The next one
// wraps below, with the same right edge. Both stay above the question.
func TestSentPicturesFitTheQuestion(t *testing.T) {
	r := newRig(t)
	r.running()
	r.alone()
	r.tt.Resize(470, 800)
	dir := t.TempDir()
	files := []contract.Attachment{
		{Label: "Image #1", Path: filepath.Join(dir, "wide.png"), Note: "PNG image, 800×200 pixels"},
		{Label: "Image #2", Path: filepath.Join(dir, "more.png"), Note: "PNG image, 200×200 pixels"},
	}
	for i, f := range files {
		if err := os.WriteFile(f.Path, pngOf(t, []int{800, 200}[i], 200, teal), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r.feed(committed("Compare [Image #1] and [Image #2]", files...))
	r.until("both pictures", func() bool {
		for _, f := range files {
			if b := r.app.thumbs.made[keyOf(f)]; b == nil || b.source.Peek() == nil {
				return false
			}
		}
		return true
	})
	a, ok := r.tt.AccessNamed("Image 1, wide.png")
	b, ok2 := r.tt.AccessNamed("Image 2, more.png")
	x, y := a.Bounds, b.Bounds
	if !ok || !ok2 || x.W < 200 || x.X < 0 || x.X+x.W > 470 || x.Y+x.H >= y.Y || math.Abs(float64(x.W-4*x.H)) > 2 || math.Abs(float64(x.X+x.W-y.X-y.W)) > 2 {
		t.Fatalf("image rectangles %v and %v", x, y)
	}
}

// Returning to a row that has left both the list and the thumbnail cache
// rebuilds the image from the file kept with the conversation.
func TestScrollBackToSavedPicture(t *testing.T) {
	k := newTalk(t)
	path := filepath.Join(t.TempDir(), "saved.png")
	f := contract.Attachment{Label: "Image #1", Path: path, Note: "PNG image, 60×30 pixels"}
	if err := os.WriteFile(path, pngOf(t, 60, 30, rust), 0o600); err != nil {
		t.Fatal(err)
	}
	cv := k.app.convs.byID["s1"]
	k.run++
	k.feed(core.RunStarted{Header: k.head()})
	event := committed(f.Mark(), f)
	event.Header = k.head()
	k.feed(event)
	k.feed(core.RunEnded{Header: k.head(), Status: core.RunStatusCompleted})
	key := keyOf(f)
	check := func() {
		t.Helper()
		k.until("the saved picture to load", func() bool {
			b := k.app.thumbs.made[key]
			return b != nil && b.source.Peek() != nil
		})
		b, ok := k.tt.AccessNamed("Image 1, saved.png")
		at := b.Bounds.Center()
		if !ok || k.tt.Image().RGBAAt(int(at.X), int(at.Y)) != rust {
			t.Fatalf("picture missing at %v", b.Bounds)
		}
	}
	check()
	for i := range 32 {
		k.arrives(fmt.Sprint("question ", i))
		cv.live.Peek().Apply(core.RunEnded{Header: k.head(), Status: core.RunStatusCompleted})
		cv.live.Notify()
	}
	k.rest()
	if first, _ := cv.view.list.Visible(); first == 0 {
		t.Fatal("the first row never left the viewport")
	}
	clear(k.app.thumbs.made)
	k.app.thumbs.order = nil
	cv.view.list.ScrollTo(0, style.Start)
	k.rest()
	check()
}

func TestFollowUpDoesNotDiscardComposedText(t *testing.T) {
	r := newRig(t)
	r.tt.Type("保留")
	r.tt.Compose("zhong", 5)
	f := handed{Path: t.TempDir()}
	r.app.addToFollowUp(f)
	settle(r.tt)
	if !r.app.draft.composing() || len(r.tiles()) != 0 {
		t.Fatal("attaching a file disturbed the input method")
	}
	r.tt.Type("中")
	r.wantDraft("保留中")
}

func TestFollowUpDoesNotSubstituteAMissingFile(t *testing.T) {
	r := newRig(t)
	path := filepath.Join(t.TempDir(), "missing.md")
	r.tt.Type("review")
	r.app.addToFollowUp(handed{Path: path})
	settle(r.tt)
	if !r.shows("Could not find missing.md") || len(r.tiles()) != 0 {
		t.Fatalf("missing file: %q", r.tt.Texts())
	}
	r.wantDraft("review")
}

func TestTrayDoesNotRepeatInTheEditor(t *testing.T) {
	r := newRig(t)
	r.pasteImage(pngOf(t, 16, 12, teal))
	r.app.handing.handPaths([]string{filepath.Join(t.TempDir(), "release.md")})
	r.tt.Type("Check the date")
	r.wantDraft("[Image #1] [File #2]Check the date")
	if got := r.app.draft.words.Peek(); got != "Check the date" {
		t.Fatalf("editor repeats attachments: %q", got)
	}
	r.app.draft.field.SetTextSelection(6, 9)
	if err := r.tt.Click("Remove File 2"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	r.wantDraft("[Image #1]Check the date")
	if err := r.tt.Click("Undo"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	r.wantDraft("[Image #1] [File #2]Check the date")
	if start, end := r.app.draft.field.TextSelection(); start != 6 || end != 9 {
		t.Fatalf("selection %d to %d", start, end)
	}
	r.tt.Type("this")
	r.wantDraft("[Image #1] [File #2]Check this date")
}
