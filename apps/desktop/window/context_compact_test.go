package window

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// compactRefusal is what the fake Daemon refuses a compaction with.
const compactRefusal = "the history is too short to compact"

// refuseCompaction sets how the fake Daemon answers the next compactions.
func (r *rig) refuseCompaction(err error) {
	r.daemon.mu.Lock()
	defer r.daemon.mu.Unlock()
	r.daemon.compactErr = err
}

// times counts the texts on screen that hold want.
func (r *rig) times(want string) int {
	return strings.Count(strings.Join(r.tt.Texts(), "\n"), want)
}

// pressCompact presses Compact now in the Context view and draws one frame,
// before the Daemon's answer reaches the window.
func (r *rig) pressCompact() {
	r.t.Helper()
	if err := r.tt.Click("Compact now"); err != nil {
		r.t.Fatalf("%v: %q", err, r.tt.Texts())
	}
	r.tt.Frame()
}

// refusedContext opens the Context view on the priced sample and has the
// Daemon refuse a compaction there.
func refusedContext(t *testing.T) (*rig, *conversation) {
	t.Helper()
	r := newRig(t)
	cv := r.openPriced()
	r.refuseCompaction(&client.Error{Message: compactRefusal})
	r.app.ToggleContext()
	settle(r.tt)
	r.pressCompact()
	r.until("the refusal shows", func() bool { return r.shows(compactRefusal) })
	return r, cv
}

// A refused Compact now says why between the heading of the compaction panel
// and its limits, and can be pressed again.
func TestContextViewShowsARefusedCompaction(t *testing.T) {
	r, _ := refusedContext(t)
	head, _ := r.tt.Find("Compact now")
	why, found := r.tt.Find("The conversation could not be compacted: " + compactRefusal + ".")
	limit, _ := r.tt.Find("Hard limit")
	if !found || why.Y < head.Y+head.H || why.Y+why.H > limit.Y {
		t.Errorf("the refusal stands at %v, the button at %v, the limit at %v", why, head, limit)
	}
	if n := r.times(compactRefusal); n != 1 {
		t.Errorf("the refusal shows %d times: %q", n, r.tt.Texts())
	}
}

// Pressing Compact now again takes the old refusal away at once: a second
// refusal of the same words shows again, and a success leaves none, in the
// Context view and over the composer.
func TestContextViewRetriesACompaction(t *testing.T) {
	r, _ := refusedContext(t)
	r.pressCompact()
	if r.shows(compactRefusal) {
		t.Fatalf("the old refusal stays: %q", r.tt.Texts())
	}
	r.until("the second refusal shows", func() bool { return r.shows(compactRefusal) })

	r.refuseCompaction(nil)
	r.pressCompact()
	r.until("the retry reaches the Daemon", func() bool { return r.daemon.count(func() int { return r.daemon.compacts }) == 3 })
	if r.shows(compactRefusal) {
		t.Errorf("the refusal stays after a success: %q", r.tt.Texts())
	}
	r.app.ToggleContext()
	settle(r.tt)
	if r.shows(compactRefusal) {
		t.Errorf("the refusal stays over the composer: %q", r.tt.Texts())
	}
}

// A compaction that ends takes the refusal of an earlier one away.
func TestACompactionThatEndsTakesTheRefusalAway(t *testing.T) {
	r, cv := refusedContext(t)
	head := core.Header{SessionID: "s1", Number: cv.state().Head() + 1}
	r.feed(core.CompactionEnded{Header: head})
	if r.shows(compactRefusal) {
		t.Errorf("the refusal stays: %q", r.tt.Texts())
	}
}

// A refused compaction belongs to its conversation.
func TestARefusedCompactionStaysWithItsConversation(t *testing.T) {
	r, _ := refusedContext(t)
	r.app.open("s2")
	r.tt.Frame()
	if r.shows(compactRefusal) {
		t.Errorf("another conversation says it: %q", r.tt.Texts())
	}
	r.app.ToggleContext()
	settle(r.tt)
	if !r.shows("Compaction") || r.shows(compactRefusal) {
		t.Errorf("the Context view of another conversation shows %q", r.tt.Texts())
	}
}

// Compact now of the More menu says its refusal over the composer, and the
// Context view says it in the compaction panel. Another failure of the
// conversation stays out of that panel.
func TestARefusedCompactionFromTheMoreMenu(t *testing.T) {
	r := newRig(t)
	cv := r.openPriced()
	r.refuseCompaction(&client.Error{Message: compactRefusal})
	if err := r.tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	r.pick("Compact now")
	r.until("the refusal shows", func() bool { return r.shows(compactRefusal) })
	if r.app.panes.shown() == paneInspection || r.times(compactRefusal) != 1 {
		t.Fatalf("over the composer: %q", r.tt.Texts())
	}

	const other = "the message could not be queued"
	cv.problem.Set(other)
	r.app.ToggleContext()
	settle(r.tt)
	if r.times(compactRefusal) != 1 || r.shows(other) {
		t.Errorf("the Context view shows %q", r.tt.Texts())
	}
}

func TestSnapshotContextRefusedCompaction(t *testing.T) {
	a := inspectionSample(t)
	// Compact now stands only while the conversation runs nothing.
	a.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "Split the chat window", UpdatedAt: fixedNow}})
	a.convs.byID["s1"].refusedCompaction.Set("The history could not be compacted: the model did not answer within 2 minutes (HTTP 529, overloaded_error). Try again in a moment.")
	snap(t, "context-compact-refused", 1320, 778, a.View)
}
