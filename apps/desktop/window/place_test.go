package window

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/ui"
)

// leaveAndReturn goes to a new conversation and back to "s1".
func (r *rig) leaveAndReturn() *conversation {
	r.t.Helper()
	r.app.startNew()
	r.tt.Advance(ended)
	if r.app.selected.Peek() != "" {
		r.t.Fatal("the new conversation did not open")
	}
	r.app.open("s1")
	r.tt.Advance(ended)
	return r.app.convs["s1"]
}

// A conversation scrolled up is where it was left when the person comes
// back to it, and one left at its end is at its end.
func TestAConversationKeepsItsPlace(t *testing.T) {
	r := newRig(t)
	r.tt.Resize(rigWidth, shortHeight)
	r.sampleUntil(lastToolResult)
	r.tt.Advance(ended)
	if cv := r.leaveAndReturn(); !cv.list.AtEnd() {
		t.Fatal("a conversation left at its end did not come back at its end")
	}
	r.tt.Scroll(ui.Point{X: rigWidth/2 + sidebarWidth/2, Y: headerHeight + scrollUp}, 0, -scrollUp)
	r.tt.Advance(ended)
	cv := r.app.convs["s1"]
	if cv.list.AtEnd() {
		t.Fatal("the view did not scroll up")
	}
	// The upper rows of the stream, over the live line that counts its time.
	top := func() []byte { return rows(r.tt, headerHeight, headerHeight+scrollUp*2).Pix }
	first, _ := cv.list.Visible()
	before := top()
	cv = r.leaveAndReturn()
	if got, _ := cv.list.Visible(); cv.list.AtEnd() || got != first {
		t.Errorf("the conversation came back at row %d, at its end %v; it was left at row %d", got, cv.list.AtEnd(), first)
	}
	if !bytes.Equal(top(), before) {
		t.Error("the conversation came back at another place than it was left at")
	}
}
