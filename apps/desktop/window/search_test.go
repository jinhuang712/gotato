package window

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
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

// searched is what the fake Daemon was asked to search for.
func (d *fakeDaemon) asked() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.searched)
}

// sampleFound is what a search for "chat.go" finds in the sample
// conversation: its first match and its third, by their items.
func sampleFound(t *testing.T) (found contract.SessionFound, third string) {
	t.Helper()
	_, cv := sampleConversation(t, nil)
	hits := findHits(streamRows(cv.live.Peek().Items(), cv.live.Peek().Run()), "chat.go")
	if len(hits) != 4 || hits[2].item == hits[0].item {
		t.Fatalf("the sample's matches are %+v", hits)
	}
	return contract.SessionFound{Session: sampleList[0], Count: 4, Matches: []contract.Match{
		{Item: hits[0].item, Text: "Split chat.go so the window only draws."},
		{Item: hits[2].item, Text: "Edited apps/desktop/window/chat.go"},
	}}, hits[2].item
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
	if r.app.pane() != paneSearch || !r.shows("Finds a conversation by its title") {
		t.Fatalf("Search opened %v, showing %q", r.app.pane(), r.tt.Texts())
	}
	r.tt.Type("chat")
	r.tt.Advance(searchPause / 2)
	r.tt.Type(".go")
	r.tt.Advance(searchPause / 2)
	if got := r.daemon.asked(); len(got) != 0 {
		t.Fatalf("a search went before the pause ended: %q", got)
	}
	r.tt.Advance(searchPause)
	r.until("the search answers", func() bool { return r.shows("1 conversation, 4 matches") })
	if got := r.daemon.asked(); !slices.Equal(got, []string{"chat.go"}) {
		t.Errorf("the Daemon was asked %q, want chat.go once", got)
	}
	if !r.shows("2 more") {
		t.Errorf("the matches not listed are not counted: %q", r.tt.Texts())
	}

	r.clickNamed("Edited apps/desktop/window/chat.go")
	r.until("the match shows", func() bool { return r.shows("3 of 4") })
	if r.app.pane() != paneBody || r.app.selected.Peek() != "s1" || r.app.find.query.Peek() != "chat.go" {
		t.Errorf("the match opened %v, %q, finding %q", r.app.pane(), r.app.selected.Peek(), r.app.find.query.Peek())
	}

	r.clickNamed("Search")
	if !r.shows("1 conversation, 4 matches") || r.app.search.text.Peek() != "chat.go" {
		t.Errorf("the way back shows %q", r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	if r.app.pane() == paneSearch {
		t.Errorf("Escape left the search open")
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
	r.until("the search answers", func() bool { return r.shows("1 conversation, 0 matches") })
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if r.app.selected.Peek() != "s1" || r.app.find.open.Peek() {
		t.Errorf("Enter opened %q, with the find open: %v", r.app.selected.Peek(), r.app.find.open.Peek())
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
		{"Read chat.go and CHAT.GO", "chat.go", []textRun{{"Read ", false}, {"chat.go", true}, {" and ", false}, {"CHAT.GO", true}}},
		{"有一笔退款还没到账", "退款", []textRun{{"有一笔", false}, {"退款", true}, {"还没到账", false}}},
		{"nothing here", "refund", []textRun{{"nothing here", false}}},
		{"refund", "", []textRun{{"refund", false}}},
	}
	for _, c := range cases {
		if got := markedRuns(c.text, c.find); !slices.Equal(got, c.want) {
			t.Errorf("markedRuns(%q, %q) = %+v, want %+v", c.text, c.find, got, c.want)
		}
	}
	if got := plural(1, "match") + ", " + plural(3, "match") + ", " + plural(2, "conversation"); got != "1 match, 3 matches, 2 conversations" {
		t.Errorf("plural writes %q", got)
	}
}
