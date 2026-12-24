package window

import (
	"bytes"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// leaveAndReturn goes to a new conversation and back to "s1".
func (r *rig) leaveAndReturn() *conversation {
	r.t.Helper()
	r.app.startNew()
	r.tt.Advance(ended)
	if r.app.convs.selected.Peek() != "" {
		r.t.Fatal("the new conversation did not open")
	}
	r.app.open("s1")
	r.tt.Advance(ended)
	return r.app.convs.byID["s1"]
}

// A conversation scrolled up is where it was left when the person comes
// back to it, and one left at its end is at its end.
func TestAConversationKeepsItsPlace(t *testing.T) {
	r := newRig(t)
	r.tt.Resize(rigWidth, shortHeight)
	r.alone()
	r.sampleUntil(lastToolResult)
	r.tt.Advance(ended)
	if cv := r.leaveAndReturn(); !cv.view.list.AtEnd() {
		t.Fatal("a conversation left at its end did not come back at its end")
	}
	r.tt.Scroll(ui.Point{X: rigWidth/2 + sidebarWidth/2, Y: headerHeight + scrollUp}, 0, -scrollUp)
	r.tt.Advance(ended)
	cv := r.app.convs.byID["s1"]
	if cv.view.list.AtEnd() {
		t.Fatal("the view did not scroll up")
	}
	// The upper rows of the stream, over the line at the top of the work that
	// says the Run goes on, which counts its time.
	bottom := float32(headerHeight + scrollUp*2)
	if live, ok := r.tt.Find("Working"); ok && live.Y < bottom {
		bottom = live.Y - gapTight
	}
	top := func() []byte { return rows(r.tt, headerHeight, bottom).Pix }
	first, _ := cv.view.list.Visible()
	before := top()
	cv = r.leaveAndReturn()
	if got, _ := cv.view.list.Visible(); cv.view.list.AtEnd() || got != first {
		t.Errorf("the conversation came back at row %d, at its end %v; it was left at row %d", got, cv.view.list.AtEnd(), first)
	}
	if !bytes.Equal(top(), before) {
		t.Error("the conversation came back at another place than it was left at")
	}
}

// A conversation whose Run is over is let go once another opens: its history
// leaves the window's memory and its Events are no longer followed. It comes
// back with its history, at the place and with the folds it was left with.
func TestAConversationThatIsOverIsLetGoAndComesBack(t *testing.T) {
	r := newRigListing(t, sampleList)
	cv := r.sampled()
	if err := r.tt.Click("Worked"); err != nil {
		t.Fatal(err)
	}
	r.tt.Resize(rigWidth, shortHeight)
	r.tt.Advance(ended)
	r.tt.Scroll(ui.Point{X: rigWidth/2 + sidebarWidth/2, Y: headerHeight + scrollUp}, 0, -scrollUp)
	r.tt.Advance(ended)
	first, _ := cv.view.list.Visible()
	before := rows(r.tt, headerHeight, headerHeight+scrollUp*2).Pix

	r.app.startNew()
	r.tt.Advance(ended)
	if cv.feed != nil || len(cv.live.Peek().Items()) != 0 {
		t.Fatalf("the window still holds %d items of the conversation it left", len(cv.live.Peek().Items()))
	}
	r.app.open("s1")
	r.until("the history is read again", func() bool { return cv.read.Peek() })
	r.tt.Advance(ended)
	if got, _ := cv.view.list.Visible(); cv.view.list.AtEnd() || got != first {
		t.Errorf("the conversation came back at row %d, at its end %v; it was left at row %d", got, cv.view.list.AtEnd(), first)
	}
	if !bytes.Equal(rows(r.tt, headerHeight, headerHeight+scrollUp*2).Pix, before) {
		t.Error("the conversation does not look as it was left")
	}
}

// A conversation left while its Run goes is followed until the Run is over,
// and let go then.
func TestAConversationThatRunsIsFollowedToItsEnd(t *testing.T) {
	r := newRigListing(t, sampleList)
	cv := r.running()
	r.app.startNew()
	r.tt.Advance(ended)
	if cv.feed == nil {
		t.Fatal("a conversation with a Run in flight was let go")
	}
	over := core.NewHeader("s1", "run-1", 0)
	over.Number = 2
	r.daemon.events <- core.RunEnded{Header: over, Status: core.RunStatusCompleted}
	r.until("the conversation is let go", func() bool { return cv.feed == nil })
}

// Whether a conversation runs whose follow ended is the list's to say: once that
// says the Run is over, nothing shows it as going, and the next message starts a
// Run with the model that is picked.
func TestARunThatEndsAfterTheFollowWasCut(t *testing.T) {
	r, cv := cutDuringARun(t)
	// The follow that the list brings is still to begin.
	cv.stop, cv.feed = func() {}, &feed{reading: true}
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	settle(r.tt)
	if r.shows("Working") || r.app.convs.running() || r.app.convs.runs("s1") {
		t.Errorf("a Run that is over shows as going: %q", r.tt.Texts())
	}
	r.say("next", 0)
	r.until("the message is sent", func() bool {
		return r.daemon.count(func() int { return len(r.daemon.prompts) + len(r.daemon.messages) }) == 1
	})
	if len(r.daemon.prompts) != 1 {
		t.Error("the message went to a Run that is over")
	}
}

// A conversation whose follow ended during a Run is read again once the list says
// that the Run is over.
func TestACutConversationIsReadAgainAsItsRunEnds(t *testing.T) {
	r, cv := cutDuringARun(t)
	over := core.NewHeader("s1", "run-1", 0)
	over.Number = cv.live.Peek().Head() + 1
	r.daemon.mu.Lock()
	r.daemon.records["s1"] = append(r.daemon.records["s1"], core.RunEnded{Header: over, Status: core.RunStatusCompleted})
	r.daemon.mu.Unlock()
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.until("the conversation is read again", func() bool { return cv.feed != nil && !cv.cut() })
	if cv.live.Peek().Run().Running {
		t.Error("the end of the Run is missing")
	}
}

// A follow that ends before it read anything leaves the history that an earlier one
// read, and says why there is no more of it.
func TestACutConversationStaysAsNothingMoreIsRead(t *testing.T) {
	r, cv := cutDuringARun(t)
	r.daemon.mu.Lock()
	r.daemon.gone = &client.Error{Message: "the Record cannot be opened"}
	r.daemon.mu.Unlock()
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.until("the second follow ends too", func() bool { return r.past("The conversation could not be read: the Record cannot be opened.") })
	if !r.past("Sort the bills") || cv.live.Peek().Run().ID != "run-1" {
		t.Errorf("the history left the window: %q", r.tt.Texts())
	}
}

// cutDuringARun opens s1, whose Run goes as the window's follow of it ends with an
// error.
func cutDuringARun(t *testing.T) (*rig, *conversation) {
	t.Helper()
	r := newRigListing(t, []contract.SessionInfo{{ID: "s1", Title: "A task"}})
	cv := r.running()
	r.feed(committed("Sort the bills"))
	r.daemon.cut <- errors.New("a frame is too large")
	r.until("the window says why", func() bool { return r.past("The conversation could not be read.") })
	return r, cv
}

// A follow that ends during a Run leaves the open conversation as it stood and
// says why, and the conversation is followed again as the person comes back to it.
func TestAConversationThatCouldNotBeReadIsFollowedAgain(t *testing.T) {
	const unread = "The conversation could not be read."
	r := newRigListing(t, []contract.SessionInfo{{ID: "s1", Title: "A task"}, {ID: "s2", Title: "Another"}})
	cv := r.running()
	r.feed(committed("Sort the bills"))
	r.daemon.cut <- errors.New("a frame is too large")
	r.until("the window says why", func() bool { return r.past(unread) })
	if !r.past("Sort the bills") {
		t.Errorf("the conversation left the window: %q", r.tt.Texts())
	}
	r.app.open("s2")
	r.until("the other conversation is read", func() bool { return r.app.convs.byID["s2"].read.Peek() })
	if held := len(cv.live.Peek().Items()); held != 0 || r.past(unread) {
		t.Errorf("the window holds %d items of a conversation that neither shows nor is followed, and shows %q", held, r.tt.Texts())
	}
	r.app.open("s1")
	r.until("the conversation is read again", func() bool { return r.past("Sort the bills") })
	if r.past(unread) || r.past("Reconnecting") {
		t.Errorf("the conversation still says it could not be read: %q", r.tt.Texts())
	}
	over := core.NewHeader("s1", "run-1", 0)
	over.Number = 3
	r.daemon.events <- core.RunEnded{Header: over, Status: core.RunStatusCompleted}
	r.until("the end of the Run", func() bool { return !cv.live.Peek().Run().Running })
}
