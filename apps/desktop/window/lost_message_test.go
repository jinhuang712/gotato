package window

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// follow is one conversation whose Events the test sends, each time the window
// follows it anew from the first on, as the Daemon does.
type follow struct {
	*rig
	watcher Watcher
	sent    []core.Event
}

// newFollow opens s1, whose Run goes, with a follow-up of the person in its
// queue. s2 is the conversation beside it.
func newFollow(t *testing.T) (*follow, *conversation) {
	r := newRig(t)
	r.daemon.held = make(chan Watcher, 8)
	r.app.convs.sessions.Set([]contract.SessionInfo{{ID: "s1", Title: "A task"}, {ID: "s2", Title: "Another"}})
	r.app.open("s1")
	f := &follow{rig: r, watcher: <-r.daemon.held}
	f.put(core.RunStarted{Header: f.head()})
	f.watcher.CaughtUp()
	cv := r.app.convs.byID["s1"]
	r.until("the Run goes", func() bool { return cv.live.Peek().Run().Running })
	r.say("my follow-up", ui.Cmd)
	f.put(core.MessageQueued{Header: f.head(), MessageID: "q1", Source: core.MessageSourceFollowUp})
	r.until("the message waits", func() bool { q := cv.live.Peek().Queue(); return len(q) == 1 && q[0].Text != "" })
	return f, cv
}

func (f *follow) head() core.Header {
	h := core.NewHeader("s1", "run-1", 0)
	h.Number = uint64(len(f.sent)) + 1
	return h
}

func (f *follow) put(e core.Event) {
	f.sent = append(f.sent, e)
	f.watcher.Apply(e)
}

// stop ends the Run, which never took the message that waits.
func (f *follow) stop() {
	f.put(core.MessageDropped{Header: f.head(), MessageID: "q1", Source: core.MessageSourceFollowUp, Why: "run_ended"})
	f.put(core.RunEnded{Header: f.head(), Status: core.RunStatusCanceled})
}

// leave opens s2, which holds nothing.
func (f *follow) leave() {
	f.app.open("s2")
	(<-f.daemon.held).CaughtUp()
	f.until("s2 is read", func() bool { return f.app.convs.byID["s2"].read.Peek() })
}

// back opens s1 again, which sends every Event once more.
func (f *follow) back(cv *conversation) {
	f.t.Helper()
	f.app.open("s1")
	f.watcher = <-f.daemon.held
	for _, e := range f.sent {
		f.watcher.Apply(e)
	}
	f.watcher.CaughtUp()
	f.until("s1 is read again", func() bool { return cv.read.Peek() && cv.live.Peek().Run().ID != "" })
}

// restored presses Restore draft and expects the composer to hold want.
func (r *rig) restored(want string) {
	r.t.Helper()
	r.clickNamed("Restore draft")
	settle(r.tt)
	if got := r.app.draft.Peek(); got != want {
		r.t.Errorf("Restore draft gives %q, want %q", got, want)
	}
}

// A message that a task did not take comes back also once the person looked at
// another conversation: no Event carries its text.
func TestADroppedMessageOutlivesALookElsewhere(t *testing.T) {
	t.Run("dropped, then looked away twice", func(t *testing.T) {
		f, cv := newFollow(t)
		f.stop()
		f.until("the line shows", func() bool { return f.shows("Restore draft") })
		for range 2 {
			f.leave()
			f.back(cv)
		}
		f.restored("my follow-up")
		f.leave()
		f.back(cv)
		if f.shows("Restore draft") {
			t.Error("a message restored once is offered again")
		}
	})
	t.Run("dropped while elsewhere", func(t *testing.T) {
		f, cv := newFollow(t)
		f.leave()
		f.stop()
		f.until("s1 is let go", func() bool { return cv.feed == nil })
		f.back(cv)
		f.restored("my follow-up")
	})
}
