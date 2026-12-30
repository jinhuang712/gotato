package window

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// clickNamed clicks the middle of the element a screen reader reads as name.
func (r *rig) clickNamed(name string) {
	r.t.Helper()
	info, ok := r.tt.AccessNamed(name)
	if !ok {
		r.t.Fatalf("nothing is named %q; the window shows %q", name, r.tt.Texts())
	}
	b := info.Bounds
	r.tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	r.tt.Frame()
}

// asked is what the fake Daemon was asked to search for: each text, with
// " by " and who said it when the search asked for one.
func (d *fakeDaemon) asked() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	asked := make([]string, len(d.searched))
	for i, q := range d.searched {
		asked[i] = q.Text
		if q.By != "" {
			asked[i] += " by " + q.By
		}
	}
	return asked
}

// sampleFound is what a search for "chat.go" finds in the sample
// conversation: its first match and its third, by their items.
func sampleFound(t *testing.T) (found contract.SessionFound, third string) {
	t.Helper()
	_, cv := sampleConversation(t, nil)
	hits := findHits(streamRows(cv.live.Peek().Items(), cv.live.Peek().Run(), nil), "chat.go")
	if len(hits) != 4 || hits[2].item == hits[0].item {
		t.Fatalf("the sample's matches are %+v", hits)
	}
	return contract.SessionFound{Session: sampleList[0], Count: 4, Matches: []contract.Match{
		{Item: hits[0].item, By: contract.SaidByPerson, Text: "Split chat.go so the window only draws."},
		{Item: hits[2].item, By: contract.SaidByAgent, Text: "Edited apps/desktop/window/chat.go"},
	}}, hits[2].item
}

// Said by asks the Daemon again for what the one chosen said, and the other
// buttons sort and filter what it found in the window, saying what they are
// set to and what they hide.
func TestTheButtonsOfASearch(t *testing.T) {
	now := time.Now()
	list := []contract.SessionInfo{
		{ID: "s1", Title: "A task", UpdatedAt: now.Add(-time.Hour)},
		{ID: "s2", Title: "The list", Workspace: "/work/list", UpdatedAt: now.Add(-2 * time.Hour)},
	}
	found := contract.SessionFound{Session: list[0], Count: 4, Matches: []contract.Match{{Item: "u1", By: contract.SaidByPerson, Text: "Split chat.go so the window only draws."}}}
	other := contract.SessionFound{Session: list[1], Count: 1, Matches: []contract.Match{{Item: "u1", By: contract.SaidByPerson, Text: "Does chat.go hold the list?"}}}
	r := newRigListing(t, list)
	r.daemon.found = []contract.SessionFound{found, other}
	r.app.OpenSearch()
	r.tt.Frame()
	r.tt.Type("chat.go")
	r.tt.Advance(searchPause)
	r.until("the search answers", func() bool { return r.shows("2 conversations · 5 matches in messages") })

	r.clickNamed("Said by")
	r.clickNamed("Agent")
	r.until("the search asks again", func() bool { return len(r.daemon.asked()) == 2 })
	if got := r.daemon.asked(); !slices.Equal(got, []string{"chat.go", "chat.go by agent"}) {
		t.Errorf("the Daemon was asked %q", got)
	}

	r.daemon.mu.Lock()
	r.daemon.found = []contract.SessionFound{other, found}
	r.daemon.mu.Unlock()
	r.clickNamed("Sort by")
	r.clickNamed("Most matches")
	if got := idsOf(r.app.search.foundShown()); !slices.Equal(got, []string{"s1", "s2"}) {
		t.Errorf("most matches first lists %q", got)
	}
	r.clickNamed("Where")
	place := r.app.spaces.places().name(other.Session.Workspace)
	// The sidebar names the folder too, so the place is chosen by its letter:
	// the first of its name, since All places holds A.
	r.tt.Key(0, ui.KeyL)
	r.tt.Frame()
	r.until("the place filters", func() bool { return r.shows("1 conversation · 1 match in messages · 1 hidden") })
	if got := idsOf(r.app.search.foundShown()); !slices.Equal(got, []string{"s2"}) {
		t.Errorf("%s lists %q", place, got)
	}
	for _, label := range []string{"Most matches", "Agent", place} {
		if !r.shows(label) {
			t.Errorf("no button says %q: %q", label, r.tt.Texts())
		}
	}
}

// The search asks the Daemon once the person stops typing, lists what it
// found, and a sentence found opens its conversation at that match. The
// search keeps its text and what it found on the way back.
func TestASearchOpensAConversationAtItsMatch(t *testing.T) {
	found, _ := sampleFound(t)
	r := newRigListing(t, sampleList)
	r.daemon.records = map[string][]core.Event{"s1": sampleEvents(t)}
	r.daemon.found = []contract.SessionFound{found}
	r.clickNamed("Search")
	if r.app.panes.shown() != paneSearch || !r.tt.Focused("Search") {
		t.Fatalf("Search opened %v, showing %q", r.app.panes.shown(), r.tt.Texts())
	}
	r.tt.Type("chat")
	r.tt.Advance(searchPause / 2)
	r.tt.Type(".go")
	r.tt.Advance(searchPause / 2)
	if got := r.daemon.asked(); len(got) != 0 {
		t.Fatalf("a search went before the pause ended: %q", got)
	}
	r.tt.Advance(searchPause)
	r.until("the search answers", func() bool { return r.shows("1 conversation · 4 matches in messages") })
	if got := r.daemon.asked(); !slices.Equal(got, []string{"chat.go"}) {
		t.Errorf("the Daemon was asked %q, want chat.go once", got)
	}
	if !r.shows("2 more") {
		t.Errorf("the matches not listed are not counted: %q", r.tt.Texts())
	}

	r.clickNamed("Edited apps/desktop/window/chat.go")
	r.until("the match shows", func() bool { return r.shows("3 of 4") })
	if r.app.panes.shown() != paneBody || r.app.convs.selected.Peek() != "s1" || r.app.find.query.Peek() != "chat.go" {
		t.Errorf("the match opened %v, %q, finding %q", r.app.panes.shown(), r.app.convs.selected.Peek(), r.app.find.query.Peek())
	}

	r.clickNamed("Search")
	if !r.shows("1 conversation · 4 matches in messages") || r.app.search.text.Peek() != "chat.go" {
		t.Errorf("the way back shows %q", r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	if r.app.panes.shown() == paneSearch {
		t.Error("Escape left the search open")
	}
}

// Enter opens nothing that an earlier text found: it looks for the text of
// the field at once, and the next Enter opens what that found.
func TestEnterOpensOnlyWhatTheTextFound(t *testing.T) {
	r := newRigListing(t, sampleList)
	r.daemon.found = []contract.SessionFound{{Session: sampleList[0]}}
	r.app.OpenSearch()
	r.tt.Frame()
	r.tt.Type("task")
	r.tt.Advance(searchPause)
	r.until("the search answers", func() bool { return r.shows("1 conversation · Title match") })
	r.daemon.mu.Lock()
	r.daemon.found = nil
	r.daemon.mu.Unlock()
	r.tt.Type("xyz")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if got := r.app.convs.selected.Peek(); got != "" || r.app.panes.shown() != paneSearch {
		t.Errorf("Enter opened %q, which an earlier text found", got)
	}
	r.until("the search looks at once", func() bool { return r.shows("No conversation holds “taskxyz”.") })
	if got := r.daemon.asked(); !slices.Equal(got, []string{"task", "taskxyz"}) {
		t.Errorf("the Daemon was asked %q", got)
	}
}

// Enter opens what was found first, a conversation found by its title alone
// opens with no find, and a search that finds nothing says so.
func TestASearchOpensWhatItFoundFirst(t *testing.T) {
	r := newRigListing(t, sampleList)
	r.daemon.found = []contract.SessionFound{{Session: sampleList[0]}}
	r.tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	r.tt.Frame()
	r.tt.Type("task")
	r.tt.Advance(searchPause)
	r.until("the search answers", func() bool { return r.shows("1 conversation · Title match") })
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if r.app.convs.selected.Peek() != "s1" || r.app.find.open.Peek() {
		t.Errorf("Enter opened %q, with the find open: %v", r.app.convs.selected.Peek(), r.app.find.open.Peek())
	}

	r.daemon.mu.Lock()
	r.daemon.found = nil
	r.daemon.mu.Unlock()
	r.app.OpenSearch()
	r.until("the search answers again", func() bool { return r.shows("No conversation holds “task”.") })
}

// A place that holds the text is marked wherever it stands, with no regard to
// case.
func TestMarkedRuns(t *testing.T) {
	cases := []struct {
		text, find string
		want       []textRun
	}{
		{"Read chat.go and CHAT.GO", "chat.go", []textRun{{text: "Read "}, {text: "chat.go", marked: true}, {text: " and "}, {text: "CHAT.GO", marked: true}}},
		{"有一笔退款还没到账", "退款", []textRun{{text: "有一笔"}, {text: "退款", marked: true}, {text: "还没到账"}}},
		{"nothing here", "refund", []textRun{{text: "nothing here"}}},
		{"refund", "", []textRun{{text: "refund"}}},
		{"The refund of May", "MAY refund", []textRun{{text: "The "}, {text: "refund", marked: true}, {text: " of "}, {text: "May", marked: true}}},
		{"refunded", "fund refund ed", []textRun{{text: "refund", marked: true}, {text: "ed", marked: true}}},
		{"abcde", "a ab bc cde", []textRun{{text: "ab", marked: true}, {text: "cde", marked: true}}},
		{"退款在五月", "五月 退款", []textRun{{text: "退款", marked: true}, {text: "在"}, {text: "五月", marked: true}}},
	}
	for _, c := range cases {
		if got := markedRuns(c.text, contract.SearchWords(c.find)...); !slices.Equal(got, c.want) {
			t.Errorf("markedRuns(%q, %q) = %+v, want %+v", c.text, c.find, got, c.want)
		}
	}
}

// A search of several words opens a conversation with its find field
// looking for each word apart, at the match found, and the field matches
// its whole text again once the person types.
func TestASearchOfSeveralWordsFindsEachWord(t *testing.T) {
	events := sampleEvents(t)
	state := timeline.New()
	for _, e := range events {
		state.Apply(e)
	}
	rows := streamRows(state.Items(), state.Run(), nil)
	hits := findHits(rows, "split", "draws")
	if len(hits) < 2 || len(findHits(rows, "split draws")) != 0 {
		t.Fatalf("the sample's matches of split and draws are %+v", hits)
	}
	target := hits[len(hits)-1].item
	first := slices.IndexFunc(hits, func(h findHit) bool { return h.item == target })
	r := newRigListing(t, sampleList)
	r.daemon.records = map[string][]core.Event{"s1": events}
	r.daemon.found = []contract.SessionFound{{Session: sampleList[0], Count: len(hits), Matches: []contract.Match{
		{Item: target, By: contract.SaidByPerson, Text: "Split chat.go so the window only draws."},
	}}}
	r.app.OpenSearch()
	r.tt.Frame()
	r.tt.Type("split draws")
	r.tt.Advance(searchPause)
	r.until("the search answers", func() bool { return r.shows("Split chat.go so the window only draws.") })

	r.clickNamed("Split chat.go so the window only draws.")
	want := findCount(first, len(hits))
	r.until("the match shows", func() bool { return r.shows(want) })
	if r.app.find.query.Peek() != "split draws" || !r.app.find.words.Peek() {
		t.Errorf("the find field looks for %q, word by word: %v", r.app.find.query.Peek(), r.app.find.words.Peek())
	}
	runs := foundRuns(findSpot{query: "split draws", words: true, item: target}, target, "", "Split it so it draws.")
	if marked := markedTexts(runs); !slices.Equal(marked, []string{"Split", "draws"}) {
		t.Errorf("the words marked are %q", marked)
	}

	r.tt.Type("!")
	r.until("the field matches its whole text", func() bool { return r.shows("No matches") })
	if r.app.find.words.Peek() {
		t.Error("typing left the field looking for each word apart")
	}
}

// markedTexts is the texts of the runs that are marked.
func markedTexts(runs []textRun) []string {
	var marked []string
	for _, r := range runs {
		if r.marked {
			marked = append(marked, r.text)
		}
	}
	return marked
}
