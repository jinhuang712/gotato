package window

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
)

// A request from the CLI opens a conversation even while Context shows.
// It keeps the unsent draft and reuses the follow the sidebar already has.
func TestOpenSessionFromAnotherView(t *testing.T) {
	r := newRig(t)
	cv := r.running()
	feed := cv.feed
	r.tt.Type("a draft")
	r.app.ToggleContext()
	settle(r.tt)
	r.app.OpenSession(cv.id)
	settle(r.tt)
	if r.app.panes.shown() != paneBody || !r.typing() || r.app.draft.Peek() != "a draft" {
		t.Fatalf("expected the conversation and its draft, got %q", r.tt.Texts())
	}
	if cv.feed != feed {
		t.Fatal("opening the same Session restarted its follow")
	}
	writes := func() int { return len(r.daemon.created) + len(r.daemon.prompts) + len(r.daemon.messages) }
	if calls := r.daemon.count(writes); calls != 0 {
		t.Fatalf("opening a Session made %d writes", calls)
	}
}

// A Session can have history even when no key is set for the home directory.
func TestOpenSessionBeforeTheCatalogArrives(t *testing.T) {
	d := unconnectedDaemon()
	d.records = map[string][]core.Event{"from-cli": sampleEvents(t)}
	r := &rig{t: t, daemon: d.fakeDaemon, posts: make(chan func(), 256)}
	r.app = New(Config{Backend: d, Post: func(fn func()) { r.posts <- fn }, Home: "/Users/sam"})
	t.Cleanup(r.app.Close)
	r.tt = ui.NewTester(r.app.View, rigWidth, rigHeight)
	r.app.Start()
	r.app.OpenSession("from-cli")
	r.until("history and catalog", func() bool { return r.app.catalog.heard() && r.app.convs.current().read.Peek() })
	if !r.shows("The window now only draws") {
		t.Fatalf("the requested conversation is hidden: %q", r.tt.Texts())
	}
}

// The first catalog may come long after the window opened. One with no key
// opens the page to connect a model over a new conversation, and moves nobody
// who opened something else.
func TestTheFirstCatalogMovesNobody(t *testing.T) {
	d := unconnectedDaemon()
	r := &rig{t: t, daemon: d.fakeDaemon, posts: make(chan func(), 256)}
	r.app = New(Config{Backend: d, Post: func(fn func()) { r.posts <- fn }, Home: "/Users/sam"})
	t.Cleanup(r.app.Close)
	r.tt = ui.NewTester(r.app.View, rigWidth, rigHeight)
	r.app.panes.showSearch()
	r.app.Start()
	r.until("the catalog", func() bool { return r.app.catalog.heard() })
	r.wantPane("after the first catalog", paneSearch)
}
