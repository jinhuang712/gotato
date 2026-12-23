package window

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A selection dragged with the pointer from one paragraph of a reply into the
// next is what Command+C copies.
func TestADraggedSelectionIsCopied(t *testing.T) {
	const first, second = "The first paragraph.", "The second paragraph."
	a := replyConversation(t, first+"\n\n"+second)
	tt := ui.NewTesterWith(a.View, rigWidth, rigHeight, ui.TesterOptions{})
	settle(tt)
	from, ok := tt.Find(first)
	to, ok2 := tt.Find(second)
	if !ok || !ok2 {
		t.Fatalf("the reply does not show: %q", tt.Texts())
	}
	// From before the first letter to past the last.
	tt.Drag(ui.Point{X: from.X, Y: from.Y + from.H/2}, ui.Point{X: to.X + to.W - 1, Y: to.Y + to.H/2})
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	if got, want := tt.Clipboard(), first+"\n"+second; got != want {
		t.Errorf("the clipboard holds %q, want %q", got, want)
	}
}

// A conversation of 1,000 messages opens at its end with only the rows in view
// made, and its first message shows once it is scrolled to.
func TestAThousandMessagesOpenAtTheirEnd(t *testing.T) {
	history, _ := longEvents(t)
	w := newLongWindow(history)
	first, last := w.cv.view.list.Visible()
	if !w.cv.view.list.AtEnd() || last-first > rowsInView {
		t.Fatalf("rows %d to %d show, at the end %v", first, last, w.cv.view.list.AtEnd())
	}
	if made := strings.Count(strings.Join(w.tt.Texts(), "\n"), "what changed in the window?"); made == 0 || made > rowsInView {
		t.Errorf("%d of the person's messages are made, want only those in view", made)
	}
	w.cv.view.list.ScrollTo(0, style.Start)
	w.tt.Advance(snapSettle)
	if _, ok := w.tt.Find("Question 0: what changed in the window?"); !ok {
		t.Errorf("the first message does not show: %q", w.tt.Texts())
	}
}

// rowsInView is the most rows a window of the size the tests draw can show,
// with the few the list keeps made around them.
const rowsInView = 20
