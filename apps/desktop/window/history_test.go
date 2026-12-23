package window

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
)

// heldConversation opens the conversation "s1" and returns the Watcher the
// window follows it with, for the test to play the Daemon's side, and the
// Events of the sample conversation.
func heldConversation(t *testing.T) (*rig, Watcher, []core.Event) {
	t.Helper()
	r := newRigListing(t, sampleList)
	r.daemon.held = make(chan Watcher, 1)
	r.app.open("s1")
	return r, <-r.daemon.held, sampleEvents(t)
}

// applied runs what the App posted and returns how many items the
// conversation shows.
func (r *rig) applied(cv *conversation) int {
	for {
		select {
		case fn := <-r.posts:
			fn()
		default:
			r.tt.Frame()
			return len(cv.live.Peek().Items())
		}
	}
}

// A conversation's history shows once it was read to its end, and what comes
// after it shows as it arrives.
func TestAConversationsHistoryShowsWhole(t *testing.T) {
	r, w, events := heldConversation(t)
	cv := r.app.convs.byID["s1"]
	last := slices.IndexFunc(events, isReply)
	for _, e := range events[:last] {
		w.Apply(e)
	}
	if n := r.applied(cv); n != 0 {
		t.Fatalf("%d items show while the history is read", n)
	}
	w.CaughtUp()
	history := r.applied(cv)
	if history == 0 {
		t.Fatal("the history does not show once it was read")
	}
	w.Apply(events[last])
	if n := r.applied(cv); n <= history && !cv.live.Peek().Run().Running {
		t.Errorf("the reply after the history does not show: %d items", n)
	}
}

// What came of a history shows when the connection drops before its end.
func TestACutHistoryShowsWhatCame(t *testing.T) {
	r, w, events := heldConversation(t)
	cv := r.app.convs.byID["s1"]
	for _, e := range events[:len(events)/2] {
		w.Apply(e)
	}
	w.Link(false)
	if n := r.applied(cv); n == 0 {
		t.Error("nothing of the history shows while the Daemon is away")
	}
}

// A Record that was replaced starts the conversation anew, with none of the
// Events of the old one, however the two arrive.
func TestAReplacedRecordStartsAnew(t *testing.T) {
	r, w, events := heldConversation(t)
	cv := r.app.convs.byID["s1"]
	for _, e := range events {
		w.Apply(e)
	}
	w.CaughtUp()
	whole := r.applied(cv)
	w.Reset()
	if n := r.applied(cv); n != whole {
		t.Errorf("%d items show while the new Record is read, want the %d of the old one", n, whole)
	}
	first := slices.IndexFunc(events, func(e core.Event) bool { _, ok := e.(core.RunStarted); return ok })
	for _, e := range events[:first+1] {
		w.Apply(e)
	}
	w.CaughtUp()
	if n := r.applied(cv); n >= whole || !cv.live.Peek().Run().Running {
		t.Errorf("%d items show of the new Record, which holds a Run that only started", n)
	}
}
