package window

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Command+F finds in the conversation: the count of the matches, Enter and
// Shift+Enter move between them, and Escape closes the field.
func TestFindInTheConversation(t *testing.T) {
	r := newRigListing(t, sampleList)
	r.sampled()
	r.tt.Key(ui.Cmd, ui.KeyF)
	r.tt.Frame()
	r.tt.Type("chat.go")
	r.tt.Frame()
	if !r.shows("1 of 4") {
		t.Fatalf("the field shows %q", r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if !r.shows("3 of 4") {
		t.Errorf("Enter twice shows %q", r.tt.Texts())
	}
	r.tt.Key(ui.Shift, ui.KeyEnter)
	r.tt.Frame()
	if !r.shows("2 of 4") {
		t.Errorf("Shift+Enter shows %q", r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	if r.app.find.open.Peek() || r.shows("2 of 4") {
		t.Errorf("Escape left the field open")
	}
}

// A match is counted each time a message, a reply or a tool line holds
// it, with no regard to case, and one inside folded work opens the fold.
func TestFindHits(t *testing.T) {
	_, cv := sampleConversation(t, nil)
	rows := streamRows(cv.live.Peek().Items(), cv.live.Peek().Run())
	hits := findHits(rows, "CHAT.GO")
	if len(hits) != 4 {
		t.Fatalf("found %d matches", len(hits))
	}
	if hits[1].fold == "" || hits[0].fold != "" {
		t.Errorf("the folds are %+v", hits)
	}
	if findHits(rows, "") != nil || findCount(0, 0) != "No matches" {
		t.Errorf("an empty query found something")
	}
}
