package window

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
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

// The person's message and a tool call's line mark each match in their
// text, the current one more strongly, and the mark follows the current
// match; the row of a match a reply holds is marked whole.
func TestFindMarksTheWords(t *testing.T) {
	_, cv := sampleConversation(t, nil)
	rows := streamRows(cv.live.Peek().Items(), cv.live.Peek().Run())
	hits := findHits(rows, "chat.go")
	kinds := map[string]timeline.ItemKind{}
	texts := map[string]string{}
	for _, it := range cv.live.Peek().Items() {
		kinds[it.ID], texts[it.ID] = it.Kind, findText(it)
	}
	ix := indexRows(rows)
	for at, h := range hits {
		marks := kinds[h.item] == timeline.ItemUser || kinds[h.item] == timeline.ItemTool
		if h.marks != marks || (markedRow(ix, hits, at) == "") != marks {
			t.Errorf("match %d, in a %v, marks %v and its row %q", at, kinds[h.item], h.marks, markedRow(ix, hits, at))
		}
		now := 0
		for _, r := range foundRuns(findSpotOf(hits, at, "chat.go"), h.item, "", texts[h.item]) {
			if r.now {
				now++
			}
		}
		if now != 1 {
			t.Errorf("match %d is marked as current %d times in %q", at, now, texts[h.item])
		}
	}
	if hits[0].marks == hits[len(hits)-1].marks {
		t.Errorf("the sample's matches are all of one kind: %+v", hits)
	}
}

// The spot of the current match counts the matches before it in its item,
// and a run of an item's text counts those of the text before it.
func TestFindSpot(t *testing.T) {
	runs := foundRuns(findSpot{query: "go", item: "a", nth: 2}, "a", "Go on, ", "go and GO")
	if len(runs) != 3 || !runs[0].marked || runs[0].now || !runs[2].now || runs[1].marked {
		t.Errorf("the runs are %+v, want the second of the text current", runs)
	}
	if runs := foundRuns(findSpot{query: "go", item: "b"}, "a", "", "go"); runs[0].now || !runs[0].marked {
		t.Errorf("a match of another item is current: %+v", runs)
	}
	hits := []findHit{{item: "a"}, {item: "b"}, {item: "b"}, {item: "c"}}
	for at, want := range []findSpot{{query: "x", item: "a"}, {query: "x", item: "b"}, {query: "x", item: "b", nth: 1}, {query: "x", item: "c"}, {query: "x", item: "a"}} {
		if got := findSpotOf(hits, at, "x"); got != want {
			t.Errorf("at %d the spot is %+v, want %+v", at, got, want)
		}
	}
	if findSpotOf(nil, 0, "x") != (findSpot{}) {
		t.Error("no match has a spot")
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
