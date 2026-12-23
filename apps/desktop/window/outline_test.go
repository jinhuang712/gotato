package window

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

// newOutline opens a conversation of n short exchanges.
func newOutline(t *testing.T, n int) *talk {
	t.Helper()
	k := newTalk(t)
	k.tt.Resize(snapWidth, shortHeight)
	for i := range n {
		k.asks(fmt.Sprint("Question ", i+1))
		k.says(fmt.Sprint("Answer ", i+1), 2)
	}
	return k
}

// press clicks the button named label, n times with one frame between.
func (k *talk) press(label string, n int) {
	k.t.Helper()
	for range n {
		if err := k.tt.Click(label); err != nil {
			k.t.Fatal(err)
		}
	}
	k.rest()
}

// Each press of the buttons under the outline puts the next of the person's
// messages at the top of the view, and quick presses go as many messages.
func TestTheOutlineStepsFromMessageToMessage(t *testing.T) {
	k := newOutline(t, 6)
	k.press("Previous message", 1)
	k.wantTop("one up", "Question 5")
	k.press("Previous message", 3)
	k.wantTop("three quick presses", "Question 2")
	k.press("Next message", 2)
	k.wantTop("two down", "Question 4")
	k.press("Next message", 2)
	k.wantTop("the newest, with little under it", "Question 6")
	k.press("Next message", 1)
	k.wantTop("nothing after it", "Question 6")
}

// Within a long reply, up goes to the message it answers first.
func TestUpGoesToTheMessageOfTheReplyInView(t *testing.T) {
	k := newOutline(t, 2)
	k.asks("A long one")
	k.says("The answer", 30)
	k.app.convs.byID["s1"].scrollToEnd()
	k.rest()
	k.press("Previous message", 1)
	k.wantTop("up within the reply", "A long one")
	k.press("Previous message", 1)
	k.wantTop("up again", "Question 2")
}

// The pointer on the lines opens the list of the messages, one that passes by
// opens nothing, and a click in the list goes there and closes it.
func TestTheOutlineListsTheMessages(t *testing.T) {
	k := newOutline(t, 6)
	lines, ok := k.tt.Find("Messages")
	if !ok {
		t.Fatalf("no outline: %q", k.tt.Texts())
	}
	k.tt.MoveTo(lines.Center())
	k.tt.MoveTo(ui.Point{X: snapWidth - 1, Y: 1})
	k.rest()
	if k.shows("Question 1") {
		t.Fatal("a pointer that passed by opened the list")
	}
	k.tt.MoveTo(lines.Center())
	k.rest()
	row, ok := k.tt.Find("Question 1")
	if !ok {
		t.Fatalf("the list does not show: %q", k.tt.Texts())
	}
	k.tt.MoveTo(row.Center())
	k.rest()
	k.press("Question 1", 1)
	k.wantTop("the first message", "Question 1")
	if k.shows("Question 6") {
		t.Errorf("the list stayed open: %q", k.tt.Texts())
	}
	// A click on a line goes to its message.
	k.tt.ClickAt(ui.Point{X: lines.X + lines.W/2, Y: lines.Y + tickPitch*2.5})
	k.tt.MoveTo(ui.Point{X: snapWidth - 1, Y: 1})
	k.rest()
	k.wantTop("the third line", "Question 3")
}

// Work that goes on does not take a person back from the message they went
// to, and the wheel over the outline scrolls the conversation.
func TestTheOutlineLeavesTheReaderThere(t *testing.T) {
	k := newOutline(t, 4)
	k.asks("The last one")
	if err := k.tt.Click("Previous message"); err != nil {
		t.Fatal(err)
	}
	k.works(3)
	k.wantTop("work arrives on the way", "Question 4")
	k.says("The answer", 3)
	k.wantTop("and a text", "Question 4")
	lines, _ := k.tt.Find("Messages")
	for range 5 {
		before := place(t, k.tt, "Answer 4")
		k.tt.Scroll(lines.Center(), 0, -scrollUp/6)
		k.rest()
		if y := place(t, k.tt, "Answer 4"); y != before+scrollUp/6 {
			t.Errorf("the wheel moved the conversation from %v to %v, want %v down", before, y, scrollUp/6)
		}
	}
}

// One message has no outline, and of more messages than lines fit only some
// have one.
func TestTheLinesFitTheirRoom(t *testing.T) {
	if k := newOutline(t, 1); k.shows("Messages") || k.shows("Next message") {
		t.Errorf("one message has an outline: %q", k.tt.Texts())
	}
	for _, c := range []struct {
		n, want int
		room    float32
	}{{3, 3, 400}, {14, 14, 400}, {1000, 14, 400}, {8, 4, 4 * tickPitch}, {8, 0, 2 * tickPitch}, {2, 2, 2 * tickPitch}} {
		if got := ticksFor(c.n, c.room); got != c.want {
			t.Errorf("%d messages in %v points: %d lines, want %d", c.n, c.room, got, c.want)
		}
	}
}

// In a long conversation each press moves at once and the same way until the
// message is at the top, and one to the first message goes all the way.
func TestALongConversationGlidesAtOnce(t *testing.T) {
	k := newOutline(t, 90)
	if err := k.tt.Click("Previous message"); err != nil {
		t.Fatal(err)
	}
	last := place(t, k.tt, "Answer 90")
	for f := range 10 {
		k.tt.Frame()
		at, ok := k.tt.Find("Answer 90")
		if !ok {
			break
		}
		if f > 0 && at.Y <= last {
			t.Fatalf("frame %d: the conversation went from %v to %v, want it to come down", f, last, at.Y)
		}
		last = at.Y
	}
	k.rest()
	k.wantTop("one up", "Question 89")
	view := k.app.convs.byID["s1"].view
	view.goTo(view.index.Peek().messages[0])
	k.rest()
	k.wantTop("the first", "Question 1")
	view.goTo(view.index.Peek().messages[60])
	k.rest()
	k.wantTop("one far below", "Question 61")
	// The list opens around the line under the pointer.
	lines, _ := k.tt.Find("Messages")
	k.tt.MoveTo(lines.Center())
	k.rest()
	for _, want := range []string{"Question 57", "Question 65"} {
		if !k.shows(want) {
			t.Errorf("the list does not show %q: %q", want, k.tt.Texts())
		}
	}
	// The row of the first line has one over it, so that it does not fade.
	k.tt.MoveTo(ui.Point{X: lines.X + lines.W/2, Y: lines.Y + 1})
	k.rest()
	over, lit, next := place(t, k.tt, "Question 53"), place(t, k.tt, "Question 54"), place(t, k.tt, "Question 55")
	if lit-over != menuRow || next-lit != menuRow {
		t.Errorf("the rows stand at %v, %v and %v", over, lit, next)
	}
}

// The outline stays where it is as the composer grows.
func TestTheOutlineStaysAsTheComposerGrows(t *testing.T) {
	k := newOutline(t, 6)
	k.tt.Resize(snapWidth, snapHeight)
	k.rest()
	before, list := place(t, k.tt, "Messages"), k.app.convs.byID["s1"].view.list.LayoutBounds().H
	k.app.draft.write("one\ntwo\nthree\nfour\nfive")
	k.rest()
	if h := k.app.convs.byID["s1"].view.list.LayoutBounds().H; h >= list {
		t.Fatalf("the conversation is %v high, as before", h)
	}
	if y := place(t, k.tt, "Messages"); y != before {
		t.Errorf("the outline went from %v to %v", before, y)
	}
}
