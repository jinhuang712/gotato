package window

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// talk plays a conversation in a window: each call is what the Daemon sends,
// with the window drawn on until it is at rest.
type talk struct {
	*rig

	run    int
	number uint64
	calls  int
	texts  int
	// at, when a test sets it, is when the next Events happen.
	at time.Time
}

// newTalk opens an empty conversation in a short window.
func newTalk(t *testing.T) *talk {
	t.Helper()
	k := &talk{rig: newRig(t)}
	k.tt.Resize(rigWidth, shortHeight)
	k.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	k.app.open("s1")
	k.feed(core.SessionCreated{Header: k.head()})
	k.until("the history is read", func() bool { return k.app.convs.byID["s1"].read.Peek() })
	return k
}

func (k *talk) head() core.Header {
	k.number++
	h := core.NewHeader("s1", models.RunID(fmt.Sprint("run-", k.run)), 1)
	h.Number = k.number
	if !k.at.IsZero() {
		h.Time = k.at
	}
	return h
}

// rest draws the window until what moves by itself is at its place.
func (k *talk) rest() {
	for range 2 * int(ended/frameStep) {
		k.tt.Advance(frameStep)
		k.tt.Frame()
	}
}

// frameStep is the time between two frames of a talk.
const frameStep = 16 * time.Millisecond

// asks sends a message that starts a Run.
func (k *talk) asks(text string) {
	k.arrives(text)
	k.rest()
}

// arrives sends a message that starts a Run, and draws nothing yet.
func (k *talk) arrives(text string) {
	k.run++
	cv := k.app.convs.byID["s1"]
	cv.place.sending = true
	cv.live.Peek().Apply(core.RunStarted{Header: k.head()})
	m := models.UserMessage(text)
	m.ID = models.MessageID(text)
	cv.live.Peek().Apply(core.MessageCommitted{Header: k.head(), Message: m, Source: "prompt"})
	cv.live.Notify()
}

// works makes n tool calls, one after the other.
func (k *talk) works(n int) {
	for range n {
		k.calls++
		id := models.ToolCallID(fmt.Sprint("call-", k.calls))
		c := call(k.t, string(id), contract.ToolBash, contract.BashArgs{Command: string(id)})
		k.feed(core.ReplyEnded{Header: k.head(), Message: models.Message{ID: models.MessageID("r-" + id), Role: models.RoleAssistant, ToolCalls: []models.ToolCall{c}}})
		k.feed(core.ToolStarted{Header: k.head(), CallID: id})
		result := models.ToolResult{CallID: id, Status: models.ToolResultStatusOK}
		k.feed(core.ToolResultCommitted{Header: k.head(), CallID: id, Status: result.Status, Message: models.Message{Role: models.RoleToolResult, ToolResult: &result}})
	}
	k.rest()
}

// says starts a text with its first line, and goes on with more lines.
func (k *talk) says(first string, more int) {
	k.texts++
	id := models.MessageID(fmt.Sprint("text-", k.texts))
	for _, piece := range append([]string{first}, strings.Split(strings.Repeat("\n\nA line of the text.|", more), "|")...) {
		if piece != "" {
			k.feed(core.TextDelta{Header: k.head(), MessageID: id, Text: piece})
			k.tt.Advance(4 * frameStep)
		}
	}
	k.rest()
}

// goesOn begins a tool call under the text.
func (k *talk) goesOn() {
	k.feed(core.ToolCallOpened{Header: k.head(), MessageID: models.MessageID(fmt.Sprint("text-", k.texts)), CallID: "next"})
	k.rest()
}

// seen reports whether text is in view, and not only made beside it.
func (k *talk) seen(text string) bool {
	at, ok := k.tt.Find(text)
	list := k.app.convs.byID["s1"].view.list.LayoutBounds()
	return ok && at.Y >= list.Y && at.Y+at.H <= list.Y+list.H
}

// wantTop fails unless text is at the top of the stream.
func (k *talk) wantTop(when, text string) {
	k.t.Helper()
	if y := place(k.t, k.tt, text); y < headerHeight+streamPad || y > headerHeight+streamPad+bubblePadY {
		k.t.Errorf("%s: %q is at %v, want it at the top; the window shows %q", when, text, y, k.tt.Texts())
	}
}

// A message goes to the top of the view. The view follows the work under it;
// when the model speaks the work folds and the message is at the top again,
// and a text longer than the view runs on below it.
func TestAMessageStandsAtTheTop(t *testing.T) {
	k := newTalk(t)
	k.asks("First question")
	k.wantTop("the first message", "First question")
	k.says("First answer", 3)
	k.asks("Second question")
	k.wantTop("a second message", "Second question")
	k.works(3)
	k.wantTop("work that fits", "Second question")
	k.works(20)
	if !k.seen("call-23") || k.seen("Second question") {
		t.Fatalf("the view did not follow the work: %q", k.tt.Texts())
	}
	k.says("On the way", 0)
	k.wantTop("the model speaks", "Second question")
	k.goesOn()
	k.works(20)
	if !k.seen("call-43") {
		t.Fatalf("the view did not follow the work that went on: %q", k.tt.Texts())
	}
	k.says("The answer", 30)
	k.wantTop("a long answer", "Second question")
	k.asks("Third question")
	k.wantTop("a third message", "Third question")
}

// A long text that turns out to be said on the way is followed by the work
// under it, and one the person scrolled in is left where it is.
func TestTheViewLeavesAReaderAlone(t *testing.T) {
	k := newTalk(t)
	k.asks("A question")
	k.works(2)
	k.says("A long word on the way", 30)
	k.wantTop("a long text", "A question")
	k.goesOn()
	k.works(1)
	if !k.seen("call-3") {
		t.Fatalf("the view did not go on with the work: %q", k.tt.Texts())
	}
	k.says("Another", 30)
	k.wantTop("the next text", "A question")
	k.tt.Scroll(ui.Point{X: rigWidth/2 + sidebarWidth/2, Y: headerHeight + scrollUp}, 0, scrollUp)
	k.rest()
	before := k.app.convs.byID["s1"].place.scroll.Y()
	k.goesOn()
	k.works(3)
	if y := k.app.convs.byID["s1"].place.scroll.Y(); y != before || before == 0 {
		t.Errorf("the view moved from %v to %v under a person who scrolled", before, y)
	}
}

// readsUp scrolls from the end of the work up to the message it answers.
func (k *talk) readsUp(text string) {
	k.t.Helper()
	k.tt.Scroll(ui.Point{X: rigWidth/2 + sidebarWidth/2, Y: headerHeight + scrollUp}, 0, -5*shortHeight)
	k.rest()
	k.wantTop("scrolled up", text)
	if k.app.convs.byID["s1"].view.list.AtEnd() {
		k.t.Fatal("the work does not reach past the view")
	}
}

// A person who reads up to the message stays there while the work under it goes
// on, also once the conversation was left and opened again. The view follows the
// work again once they are back at its end.
func TestTheViewLeavesAReaderAtTheMessageAlone(t *testing.T) {
	k := newTalk(t)
	k.asks("A question")
	k.works(20)
	k.readsUp("A question")
	k.works(3)
	k.wantTop("work that goes on", "A question")
	k.leaveAndReturn()
	k.works(3)
	k.wantTop("work that goes on after a return", "A question")
	k.app.convs.byID["s1"].scrollToEnd()
	k.rest()
	k.works(3)
	if !k.seen("call-29") {
		t.Errorf("the view did not follow the work from its end: %q", k.tt.Texts())
	}
}

// The answer to one who reads the message is written under it, with the message
// in its place while the work folds away and as the answer outgrows the view.
func TestAnAnswerLeavesAReaderAtTheMessage(t *testing.T) {
	k := newTalk(t)
	k.asks("A question")
	k.works(20)
	k.readsUp("A question")
	k.feed(core.TextDelta{Header: k.head(), MessageID: "answer", Text: "The answer"})
	for range 2 * foldTime / frameStep {
		k.feed(core.TextDelta{Header: k.head(), MessageID: "answer", Text: "\n\nA line of the text."})
		k.tt.Advance(frameStep)
		k.wantTop("while the work folds and the answer grows", "A question")
	}
	k.rest()
	k.wantTop("a long answer", "A question")
}

// A text that stands under its message goes on to be followed by the work, also
// once the conversation was left and opened again.
func TestATextThatStandsIsFollowedAfterAReturn(t *testing.T) {
	k := newTalk(t)
	k.asks("A question")
	k.works(20)
	k.says("A long word on the way", 30)
	k.wantTop("a long text", "A question")
	k.leaveAndReturn()
	k.wantTop("a long text after a return", "A question")
	k.goesOn()
	k.works(1)
	if !k.seen("call-21") {
		t.Errorf("the view did not go on with the work: %q", k.tt.Texts())
	}
}

// A person who scrolled in a text and comes back to its message goes on with the
// view. One who comes back once the model works again reads there.
func TestTheViewGoesOnWithOneWhoComesBackToTheText(t *testing.T) {
	over := ui.Point{X: rigWidth/2 + sidebarWidth/2, Y: headerHeight + scrollUp}
	for _, late := range []bool{false, true} {
		k := newTalk(t)
		k.asks("A question")
		k.says("A long word on the way", 30)
		k.tt.Scroll(over, 0, scrollUp)
		k.rest()
		if late {
			k.goesOn()
		}
		k.tt.Scroll(over, 0, -scrollUp)
		k.rest()
		k.wantTop("back at the message", "A question")
		if !late {
			k.goesOn()
		}
		k.works(20)
		if follows := k.seen("call-20"); follows == late {
			t.Errorf("back after the work began %v: the view follows the work: %v", late, follows)
		}
	}
}

// A person whom the outline takes to the message stays there as well.
func TestTheViewStaysWhereTheOutlineLeads(t *testing.T) {
	k := newTalk(t)
	k.asks("A question")
	k.works(20)
	v := k.app.convs.byID["s1"].view
	v.goTo(v.index.Peek().newest())
	k.rest()
	k.wantTop("led to the message", "A question")
	k.works(3)
	k.wantTop("work that goes on", "A question")
}

// A message glides up to the top as it arrives, and nothing offers to jump to
// the end on the way. What the model said on the way and the work under it
// fold away over the same time as a fold, with the new text in view.
func TestTheStreamGlidesAndFolds(t *testing.T) {
	k := newTalk(t)
	k.asks("First question")
	k.says("First answer", 3)
	k.arrives("Second question")
	last := float32(shortHeight)
	for range foldTime / frameStep {
		k.tt.Frame()
		y := place(t, k.tt, "Second question")
		if y > last || k.shows("Jump to latest") {
			t.Fatalf("the message went from %v to %v: %q", last, y, k.tt.Texts())
		}
		last = y
	}
	k.rest()
	k.works(20)
	k.says("On the way", 0)
	k.goesOn()
	k.works(20)
	k.feed(core.TextDelta{Header: k.head(), MessageID: "answer", Text: "The answer"})
	for i := range foldTime / frameStep {
		k.tt.Frame()
		if !k.seen("The answer") {
			t.Fatalf("frame %d: the text is at %v, out of view", i, place(t, k.tt, "The answer"))
		}
	}
	k.rest()
	k.wantTop("the answer", "Second question")
	if k.past("On the way") {
		t.Errorf("what was said on the way still stands: %q", k.tt.Texts())
	}
}

// Nothing offers to jump to the end of a conversation that is whole in view:
// the room under the newest message, which lets it stand at the top, is no
// part of it.
func TestTheJumpHidesWhileOnlyRoomIsBelow(t *testing.T) {
	c := newChat(t)
	c.say("Sort my downloads folder by type", "Done. Pictures, documents and installers each have a folder of their own.")
	c.say("Now split each folder by month", "Each folder is split by month now.")
	settle(c.r.tt)
	if !c.r.shows("Sort my downloads folder by type") || !c.r.shows("Each folder is split by month now.") {
		t.Fatalf("the conversation is not whole in view: %q", c.r.tt.Texts())
	}
	if c.r.shows("Jump to latest") {
		t.Error("the jump shows while all of the conversation is in view")
	}
}

// Nothing offers to jump to the end while only the room of the bar under the
// last reply is out of view, which shows nothing until the pointer is there.
func TestTheJumpShowsOnceSomethingIsOutOfView(t *testing.T) {
	k := newTalk(t)
	k.asks("A question")
	k.says("The answer", 30)
	k.app.convs.byID["s1"].scrollToEnd()
	k.rest()
	over := ui.Point{X: rigWidth/2 + sidebarWidth/2, Y: headerHeight + scrollUp}
	for _, want := range []bool{false, true} {
		k.tt.Scroll(over, 0, -(barGap+barHeight)*3/4)
		k.rest()
		if got := k.shows("Jump to latest"); got != want {
			t.Errorf("the jump shows: %t, want %t, with %v of the conversation below the view", got, want, k.app.convs.byID["s1"].place.scroll.MaxY()-k.app.convs.byID["s1"].place.scroll.Y())
		}
	}
}

// A new question leaves extra room after both a reply and a stop notice.
func TestExchangesStandApart(t *testing.T) {
	c := newChat(t)
	c.say("First question", "First answer")
	run := c.ask("Second question")
	c.r.feed(core.RunEnded{Header: c.head(run), Status: core.RunStatusCanceled})
	c.say("Third question", "Third answer")
	cv := c.r.app.convs.byID["s1"]
	cv.place.top.Set("") // Measure every exchange at its natural height.
	settle(c.r.tt)

	v := cv.view
	if got := v.gapOver(1); got != 0 {
		t.Errorf("extra space between the first question and its answer = %v, want 0", got)
	}
	keys := v.index.Peek().messages
	want := []float32{32, 50, 0}
	if len(keys) != len(want) {
		t.Fatalf("got exchanges %q, want %d", keys, len(want))
	}
	for i, key := range keys {
		made := v.made[key]
		gap := made.whole.LayoutBounds().H - made.rows.LayoutBounds().H
		if math.Abs(float64(gap-want[i])) > 0.01 {
			t.Errorf("gap below %q = %v, want %v", key, gap, want[i])
		}
	}
}
