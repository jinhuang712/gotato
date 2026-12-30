package window

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// findHits searches one snapshot of the conversation.
func findHits(rows []streamRow, needles ...string) []findHit {
	return newFindTexts().hits(rows, findSpot{query: strings.Join(needles, " "), words: len(needles) > 1}, detailDefault)
}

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
		t.Error("Escape left the field open")
	}
}

// Search the text a reader sees, even while its exchange is offscreen.
func TestFindInMarkdown(t *testing.T) {
	text := "# **Go** home\n\n[guide](https://go.dev/go)\n\n| Go | link |\n|---|---|\n| 中文 | page |\n\n```go\ngo run\n```"
	rows := []streamRow{{item: &timeline.Item{ID: "a", Kind: timeline.ItemReply, Text: text}}}
	query := ui.NewSignal("")
	marks := &ui.TextHighlight{Terms: func() []string { return []string{query.Get()} }}
	tt := ui.NewTester(func() { markdown.View(text, nil).HighlightText(marks) }, rigWidth, rigHeight)
	for term, want := range map[string]int{"go": 3, "go home": 1, "guide": 1, "中文": 1, "https": 0, "go link": 0} {
		query.Set(term)
		settle(tt)
		if got := len(findHits(rows, term)); got != want || marks.Count() != want {
			t.Errorf("%q found %d matches and drew %d marks, want %d", term, got, marks.Count(), want)
		}
	}
}

func TestFindMovesWithinALongReply(t *testing.T) {
	k := newTalk(t)
	gap := strings.Repeat("A line of the answer.\n\n", 32)
	k.exchange("What changed?", "First **match**\n\n"+gap+"Last match\n\n"+gap)
	k.tt.Key(ui.Cmd, ui.KeyF)
	k.tt.Type("match")
	k.rest()
	if !k.shows("1 of 2") || !k.seen("First match") {
		t.Fatal("the first match is out of view")
	}
	k.tt.Key(0, ui.KeyEnter)
	k.rest()
	if !k.shows("2 of 2") || !k.seen("Last match") {
		t.Fatal("Enter did not reach the second match in the same reply")
	}
	k.tt.Key(ui.Shift, ui.KeyEnter)
	k.rest()
	if !k.seen("First match") {
		t.Fatal("Shift+Enter did not return to the first match")
	}
}

func TestFindRevisitsOneMatch(t *testing.T) {
	k := newTalk(t)
	gap := strings.Repeat("Another line.\n\n", 24)
	k.exchange("Where?", gap+"One needle\n\n"+gap)
	k.exchange("Next question", gap+"Done.")
	k.tt.Key(ui.Cmd, ui.KeyF)
	k.tt.Type("needle")
	k.rest()
	if !k.seen("One needle") {
		t.Fatal("the match in an earlier exchange is out of view")
	}
	k.app.convs.byID["s1"].view.list.ScrollBy(540)
	k.rest()
	if k.seen("One needle") {
		t.Fatal("the reader could not scroll away")
	}
	k.tt.Key(0, ui.KeyEnter)
	k.rest()
	if !k.seen("One needle") {
		t.Fatal("Enter did not return to the only match")
	}
}

func TestFindKeepsTheFirstMessageClearOfTheField(t *testing.T) {
	k := newTalk(t)
	k.exchange("Find this", "Short answer")
	k.tt.Key(ui.Cmd, ui.KeyF)
	k.tt.Type("this")
	k.rest()
	message := findIn(t, k.tt, "Find this")
	closeButton := findIn(t, k.tt, "Close")
	if message.Y < closeButton.Y+closeButton.H {
		t.Fatalf("the field at %v covers the first message at %v", closeButton, message)
	}
}

func TestFindOpensWorkAtTheMatchedWord(t *testing.T) {
	k := newTalk(t)
	k.asks("Check the file.")
	k.says(strings.Repeat("One more paragraph.\n\n", 26)+"Look here", 15)
	k.works(1)
	k.says("Done", 0)
	k.tt.Key(ui.Cmd, ui.KeyF)
	k.tt.Type("here")
	k.rest()
	if !k.seen("Look here") {
		t.Fatal("the folded reply did not open at the matched word")
	}
}

func TestFindWhileAReplyStreams(t *testing.T) {
	k := newTalk(t)
	k.asks("Check this")
	k.tt.Key(ui.Cmd, ui.KeyF)
	k.tt.Type("退款")
	k.says("已**退款**，记录在[这里](https://example.org/退款)。", 0)
	if !k.shows("1 of 1") {
		t.Error("Find did not pick up the streamed word")
	}
}

// Global search also indexes link destinations. A result there must
// still take the reader to the reply that contains the link.
func TestFindOpensASourceOnlySearchResult(t *testing.T) {
	k := newTalk(t)
	k.exchange("Where?", "[Guide](https://example.com/reference)")
	cv := k.app.convs.byID["s1"]
	item := cv.live.Peek().Items()[1].ID
	k.exchange("Anything else?", strings.Repeat("More text.\n\n", 48))
	k.app.search.found.Set(searchFound{text: "reference"})
	k.app.search.openFound("s1", item)
	k.rest()
	if !k.seen(iconed("Guide")) || k.app.find.target.Peek().item != "" {
		t.Fatal("the link destination did not lead back to its reply")
	}
}

// Each message, reply and tool line marks its own matches.
func TestFindMarksTheWords(t *testing.T) {
	_, cv := sampleConversation(t, nil)
	rows := streamRows(cv.live.Peek().Items(), cv.live.Peek().Run(), nil)
	hits := findHits(rows, "chat.go")
	seen := newFindTexts()
	texts := map[string]string{}
	for _, it := range cv.live.Peek().Items() {
		texts[it.ID] = seen.text(it, detailDefault)
	}
	for at, h := range hits {
		if row := markedRow(hits, at); row != "" {
			t.Errorf("match %d marks its whole row %q", at, row)
		}
		now := 0
		for _, r := range foundRuns(findSpotOf(hits, at, findSpot{query: "chat.go"}), h.item, "", texts[h.item]) {
			if r.now {
				now++
			}
		}
		if now != 1 {
			t.Errorf("match %d is marked as current %d times in %q", at, now, texts[h.item])
		}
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
		if got := findSpotOf(hits, at, findSpot{query: "x"}); got != want {
			t.Errorf("at %d the spot is %+v, want %+v", at, got, want)
		}
	}
	if findSpotOf(nil, 0, findSpot{query: "x"}) != (findSpot{}) {
		t.Error("no match has a spot")
	}
}

// A match is counted each time a message, a reply or a tool line holds
// it, with no regard to case, and one inside folded work opens the fold.
func TestFindHits(t *testing.T) {
	_, cv := sampleConversation(t, nil)
	rows := streamRows(cv.live.Peek().Items(), cv.live.Peek().Run(), nil)
	hits := findHits(rows, "CHAT.GO")
	if len(hits) != 4 {
		t.Fatalf("found %d matches", len(hits))
	}
	if !hits[1].folded || hits[0].folded {
		t.Errorf("the folds are %+v", hits)
	}
	if findHits(rows, "") != nil || findCount(0, 0) != "No matches" {
		t.Error("an empty query found something")
	}
}
