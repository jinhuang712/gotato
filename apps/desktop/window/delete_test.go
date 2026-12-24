package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// A conversation whose delete is answered late is let go, and the person stays
// in what they opened meanwhile, with the keyboard.
func TestADeleteAnsweredLateMovesNobody(t *testing.T) {
	for where, c := range map[string]struct {
		leave func(a *App)
		stand paneKind
	}{
		"in Settings":    {func(a *App) { a.panes.showPage(pageKeymap) }, paneSettings},
		"in the search":  {func(a *App) { a.panes.showSearch() }, paneSearch},
		"where they are": {func(*App) {}, paneBody},
		// A card is one of the conversation, and goes with it.
		"on its Context": {func(a *App) { a.ToggleContext() }, paneBody},
	} {
		t.Run(where, func(t *testing.T) {
			r := listedRig(t, false)
			r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}, {ID: "s2", Title: "Another"}})
			r.app.open("s1")
			r.daemon.deleteGate = make(chan struct{})
			r.app.remove("s1")
			c.leave(r.app)
			settle(r.tt)
			close(r.daemon.deleteGate)
			r.until("the conversation is let go", func() bool { return r.app.convs.selected.Peek() == "" })
			r.wantPane("after the delete", c.stand)
		})
	}
}

// errDeleted is how the Daemon answers for a conversation it has no more.
var errDeleted = &client.Error{Code: "not_found", Message: "no Session", NotRun: true}

// A conversation that another Client deletes while the person is in it is let
// go, and the window says so. The person keeps what they typed, and what they
// opened over it.
func TestAConversationDeletedElsewhereIsLetGo(t *testing.T) {
	for where, c := range map[string]struct {
		leave func(a *App)
		stand paneKind
	}{
		"in the conversation": {func(*App) {}, paneBody},
		"in Settings":         {func(a *App) { a.panes.showPage(pageKeymap) }, paneSettings},
		"on its Context":      {func(a *App) { a.ToggleContext() }, paneBody},
	} {
		t.Run(where, func(t *testing.T) {
			r := newRig(t)
			r.opened(t)
			r.app.unsent.Set([]unsent{{session: "s1", text: "refused", why: "It was refused."}})
			r.tt.Type("half a thought")
			c.leave(r.app)
			settle(r.tt)
			r.daemon.cut <- errDeleted
			r.until("the conversation is let go", func() bool { return r.app.convs.selected.Peek() == "" })
			r.wantPane("after the delete", c.stand)
			if r.app.convs.byID["s1"] != nil || r.app.problem.Peek() != lineDeleted {
				t.Errorf("the window still holds the conversation, or says %q", r.app.problem.Peek())
			}
			if got := r.app.draft.Peek(); got != "half a thought" {
				t.Errorf("the composer holds %q", got)
			}
			if all := r.app.unsent.Peek(); len(all) != 1 || all[0].session != "" {
				t.Errorf("the refused message is kept as %+v, with a conversation nobody can open", all)
			}
		})
	}
}

// A message that was on its way to a conversation as somebody deleted it comes
// back to the person.
func TestAMessageToADeletedConversationComesBack(t *testing.T) {
	r := slowRig(t)
	r.opened(t)
	r.say("do it", 0)
	r.pump("the message is sent", func() bool { return r.daemon.count(func() int { return len(r.daemon.prompts) }) == 1 })
	r.daemon.cut <- errDeleted
	r.until("the conversation is let go", func() bool { return r.app.convs.selected.Peek() == "" })
	r.daemon.slow <- errDeleted
	r.until("the message is back", func() bool { return r.app.draft.Peek() == "do it" })
}

// The text of an earlier message that the person is changing stays, over what
// the composer held before it.
func TestAnEditOfADeletedConversationStays(t *testing.T) {
	r := newRig(t)
	r.opened(t)
	r.tt.Type("a draft")
	r.app.draft.edit(&timeline.Item{ID: "m1", Message: "m1"}, func() string { return "the old text" })
	r.tt.Type(", changed")
	settle(r.tt)
	r.daemon.cut <- errDeleted
	r.until("the conversation is let go", func() bool { return r.app.convs.selected.Peek() == "" })
	if got, want := r.app.draft.Peek(), "the old text, changed\n\na draft"; got != want {
		t.Errorf("the composer holds %q, want %q", got, want)
	}
}
