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
