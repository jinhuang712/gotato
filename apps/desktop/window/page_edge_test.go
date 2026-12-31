package window

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// edgeNear is how far from the place it was meant for an edge may stand.
const edgeNear = 1

// edgeAt is where a test takes the handle of the edge: its middle.
func (r *cardRig) edgeAt() ui.Point {
	r.t.Helper()
	handle, ok := r.tt.AccessNamed(edgeName)
	if !ok {
		r.t.Fatalf("no edge to drag: %q", r.tt.Texts())
	}
	return ui.Point{X: handle.Bounds.X + handle.Bounds.W/2, Y: handle.Bounds.Y + handle.Bounds.H/2}
}

// pull drags the edge by dx and lets go.
func (r *cardRig) pull(dx float32) {
	r.t.Helper()
	from := r.edgeAt()
	r.tt.Drag(from, ui.Point{X: from.X + dx, Y: from.Y})
	settle(r.tt)
}

// wantBeside checks how wide the conversation stands beside the page, and that it
// can be read and written in only when it does.
func (r *cardRig) wantBeside(when string, want float32) {
	r.t.Helper()
	if got := r.app.edge.shown.Peek(); math.Abs(float64(got-want)) > edgeNear {
		r.t.Errorf("%s: %.0f points of the conversation show, want %.0f", when, got, want)
	}
	field, there := r.app.draft.field.Bounds(), false
	for _, el := range r.tt.AccessAll() {
		there = there || el.Bounds == field && field.W > 0
	}
	if there != (want > 0) {
		r.t.Errorf("%s: the composer is in reach: %v, want %v", when, there, want > 0)
	}
}

// everyPage opens each page there is over a conversation.
func everyPage() map[string]inspectionTarget {
	pages := map[string]inspectionTarget{
		"Usage":  {card: usageTarget},
		"a file": {file: &fileTarget{Label: "File #1", Path: "/nowhere/notes.md"}},
	}
	for _, kind := range cardDeck() {
		pages[kind.title] = inspectionTarget{card: kind.name}
	}
	return pages
}

// Every page covers the conversation as it opens. Its edge is dragged to see the
// conversation beside it, and comes to rest at the nearest of a few widths.
func TestEveryPageCanBeDraggedAside(t *testing.T) {
	r, k := filesRig(t, workFiles...)
	for name, target := range everyPage() {
		k.app.panes.showInspection(target)
		settle(r.tt)
		r.wantBeside(name+" as it opens", 0)
		frame := r.app.edge.room()
		r.pull(frame * 0.4)
		r.wantBeside(name+" dragged to two fifths", r.app.edge.stops(frame)[2])
		r.pull(-frame)
		r.wantBeside(name+" dragged back", 0)
		r.pull(frame)
		r.wantBeside(name+" dragged as far as it goes", r.app.edge.stops(frame)[3])
		k.app.panes.close()
		settle(r.tt)
	}
}

// While the edge is held it stands where the pointer has it. Let go near the
// start, the page covers the conversation again.
func TestTheEdgeFollowsThePointer(t *testing.T) {
	r, k := filesRig(t, workFiles...)
	k.app.panes.showInspection(inspectionTarget{card: cardFiles})
	settle(r.tt)
	from := r.edgeAt()
	r.tt.Press(from, 0)
	for _, dx := range []float32{40, 90, 137} {
		r.tt.MoveTo(ui.Point{X: from.X + dx, Y: from.Y + dx/2})
		r.tt.Frame()
		if got := r.app.edge.shown.Peek(); math.Abs(float64(got-dx)) > edgeNear {
			t.Errorf("dragged by %.0f, the edge stands at %.0f", dx, got)
		}
	}
	r.tt.Release(ui.Point{X: from.X + 137, Y: from.Y})
	settle(r.tt)
	r.wantBeside("let go near the start", 0)
}

// Leaving a page puts its edge back, while going from one page to another keeps
// the conversation where it is.
func TestTheEdgeStaysFromPageToPage(t *testing.T) {
	r, k := filesRig(t, workFiles...)
	k.app.panes.showInspection(inspectionTarget{card: cardFiles})
	settle(r.tt)
	r.pull(500)
	beside := r.app.edge.shown.Peek()
	k.app.panes.showInspection(inspectionTarget{card: cardContext})
	settle(r.tt)
	r.wantBeside("another page", beside)
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	if k.app.panes.shown() != paneBody {
		t.Fatal("Escape did not close the page")
	}
	k.app.panes.showInspection(inspectionTarget{card: cardContext})
	settle(r.tt)
	r.wantBeside("a page opened anew", 0)
}

// The keyboard moves the edge between the places a drag can leave it at, and a
// double click opens and closes it.
func TestTheEdgeWithoutADrag(t *testing.T) {
	r, k := filesRig(t, workFiles...)
	k.app.panes.showInspection(inspectionTarget{card: cardFiles})
	settle(r.tt)
	if err := r.tt.Focus(edgeName); err != nil {
		t.Fatal(err)
	}
	stops := r.app.edge.stops(r.app.edge.room())
	for i, key := range []ui.Key{ui.KeyRight, ui.KeyRight, ui.KeyRight, ui.KeyRight} {
		r.tt.Key(0, key)
		settle(r.tt)
		r.wantBeside("moved right", stops[min(i+1, len(stops)-1)])
	}
	r.tt.Key(0, ui.KeyLeft)
	settle(r.tt)
	r.wantBeside("moved left", stops[2])
	r.tt.Key(0, ui.KeyHome)
	settle(r.tt)
	r.wantBeside("moved to the start", 0)
	r.tt.ClickCount(r.edgeAt(), 2)
	settle(r.tt)
	r.wantBeside("a double click", stops[2])
	r.tt.ClickCount(r.edgeAt(), 2)
	settle(r.tt)
	r.wantBeside("another double click", 0)
}

// Beside a page the conversation works as it does alone: a message is sent, a Run
// is stopped, and Escape closes the page before it could stop one.
func TestTheConversationWorksBesideAPage(t *testing.T) {
	r, k := filesRig(t, workFiles...)
	k.app.panes.showInspection(inspectionTarget{card: cardFiles})
	settle(r.tt)
	r.pull(500)
	k.running()
	settle(r.tt)
	if err := r.tt.Click("Stop"); err != nil {
		t.Fatalf("no Stop beside the page: %v", err)
	}
	k.until("the Run is stopped", func() bool {
		k.daemon.mu.Lock()
		defer k.daemon.mu.Unlock()
		return k.daemon.aborts == 1
	})
	k.app.draft.focus()
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	if k.app.panes.shown() != paneBody {
		t.Error("Escape left the page open")
	}
	k.daemon.mu.Lock()
	defer k.daemon.mu.Unlock()
	if k.daemon.aborts != 1 {
		t.Errorf("Escape over a page stopped the Run: %d stops", k.daemon.aborts)
	}
}

// Find opens in the conversation beside a page, and Escape closes it before the page.
func TestFindBesideAPage(t *testing.T) {
	r, k := filesRig(t, workFiles...)
	k.app.panes.showInspection(inspectionTarget{card: cardFiles})
	settle(r.tt)
	find := k.app.prefs.keys[shortcutFind]
	r.tt.Key(find.Mods, find.Key)
	settle(r.tt)
	if k.app.find.open.Peek() {
		t.Error("find opened in a conversation that is covered")
	}
	r.pull(500)
	r.tt.Key(find.Mods, find.Key)
	settle(r.tt)
	if !k.app.find.open.Peek() {
		t.Fatal("find did not open beside the page")
	}
	k.app.draft.focus()
	for _, want := range []paneKind{paneInspection, paneBody} {
		r.tt.Key(0, ui.KeyEscape)
		settle(r.tt)
		if k.app.find.open.Peek() || k.app.panes.shown() != want {
			t.Errorf("Escape left find open: %v, on pane %v, want %v", k.app.find.open.Peek(), k.app.panes.shown(), want)
		}
	}
}

// In every window the edge leaves both sides the room they need, and follows the
// window as it changes.
func TestTheEdgeInEveryWindow(t *testing.T) {
	r, k := filesRig(t, workFiles...)
	k.app.panes.showInspection(inspectionTarget{card: cardFiles})
	settle(r.tt)
	r.pull(900)
	for _, size := range []image.Point{{X: 1600, Y: 1000}, {X: 1100, Y: 800}, {X: 900, Y: 700}, {X: minWidth, Y: minHeight}} {
		r.tt.Resize(float32(size.X), float32(size.Y))
		settle(r.tt)
		frame, beside := r.app.edge.room(), r.app.edge.shown.Peek()
		if beside < roomStop || beyond(frame, 0)-beside < pageLeast {
			t.Errorf("%v: the conversation has %.0f and the page %.0f", size, beside, frame-beside)
		}
		r.wantBeside("in another window", r.app.edge.stops(frame)[3])
	}
}

// gripShows is how far the grip of the page shows and is held, once it came to rest.
func (r *cardRig) gripShows(when string, shown, press float32) {
	r.t.Helper()
	r.tt.Advance(gripRest)
	settle(r.tt)
	if g := r.app.edge.grip; g.shown.Peek() != shown || g.press.Peek() != press {
		r.t.Errorf("%s: the grip shows %v and is held %v, want %v and %v", when, g.shown.Peek(), g.press.Peek(), shown, press)
	}
}

// The edge of a page has the grip of the edges of the window: it comes where the pointer
// rests, stays where it was taken and goes with the pointer.
func TestTheGripOfAPage(t *testing.T) {
	r, k := filesRig(t, workFiles...)
	k.app.panes.showInspection(inspectionTarget{card: cardFiles})
	r.gripShows("a page that opens", 0, 0)
	at := r.edgeAt()
	r.tt.MoveTo(at)
	r.tt.Advance(gripRest / 2)
	if r.app.edge.grip.shown.Peek() > 0 {
		t.Error("the grip flashed on a passing pointer")
	}
	r.gripShows("the pointer rests on the edge", 1, 0)
	pin := r.app.edge.grip.at.pin
	r.tt.MoveTo(ui.Point{X: at.X, Y: at.Y + 60})
	if got := r.app.edge.grip.at.pin; got != pin+60 {
		t.Errorf("the grip stands at %.0f, want it at %.0f with the pointer", got, pin+60)
	}
	r.tt.Press(ui.Point{X: at.X, Y: at.Y + 60}, 0)
	r.tt.MoveTo(ui.Point{X: at.X + 200, Y: at.Y - 100})
	r.gripShows("the edge is held", 1, 1)
	if got := r.app.edge.grip.at.pin; got != pin+60 {
		t.Errorf("the held grip went to %.0f from %.0f", got, pin+60)
	}
	r.tt.Release(ui.Point{X: at.X + 200, Y: at.Y - 100})
	r.tt.MoveTo(ui.Point{X: at.X + 600, Y: at.Y})
	r.gripShows("the edge is let go", 0, 0)
	r.tt.Key(0, ui.KeyTab)
	if err := r.tt.Focus(edgeName); err != nil {
		t.Fatal(err)
	}
	r.tt.Key(0, ui.KeyRight)
	r.gripShows("the keyboard is on the edge", 1, 0)
	r.tt.SetZoom(2)
	settle(r.tt)
	at = r.edgeAt()
	r.tt.MoveTo(at)
	r.gripShows("the pointer rests on the edge at 200%", 1, 0)
	if got := r.app.edge.grip.at.pin; math.Abs(got-float64(at.Y-2*r.app.edge.grip.box.LayoutBounds().Y)) != gripAside {
		t.Errorf("at 200%% the grip stands at %.0f beside a pointer at %.0f", got, at.Y)
	}
}

// Where the page stands at the edge of the window, the window's own grip is the only one.
func TestTheGripLeavesTheWindowItsEdge(t *testing.T) {
	r, k := filesRig(t, workFiles...)
	k.app.panes.showInspection(inspectionTarget{card: cardFiles})
	k.app.ToggleSidebar()
	settle(r.tt)
	at := r.edgeAt()
	if at.X > edgeReach {
		t.Fatalf("the page starts at %.0f, not at the edge of the window", at.X)
	}
	r.tt.MoveTo(ui.Point{X: gripRim - 1, Y: at.Y})
	r.gripShows("at the edge of the window", 0, 0)
	r.tt.MoveTo(ui.Point{X: gripRim + 2, Y: at.Y})
	r.gripShows("beside it", 1, 0)
}

// The conversation as it stands beside a page, for a person to look at.
func TestSnapshotBesideAPage(t *testing.T) {
	r, k := filesRig(t, workFiles...)
	k.answers("Sorted 42 invoices by month and wrote the summary.")
	k.rest()
	view := func() {
		k.app.panes.showInspection(inspectionTarget{card: cardContext})
		k.app.View()
	}
	for name, size := range map[string]image.Point{"beside": pageSnapshot, "beside-narrow": narrowSnapshot} {
		snapEach(t, name, size, view, func(tt *ui.Tester) {
			settle(tt)
			k.app.edge.rest(edgeUsual)
			tt.MoveTo((&cardRig{r.t, k.app, tt}).edgeAt())
		})
	}
	snapEach(t, "edge-over", pageSnapshot, view, func(tt *ui.Tester) {
		k.app.edge.rest(0)
		settle(tt)
		tt.MoveTo((&cardRig{r.t, k.app, tt}).edgeAt())
		tt.Advance(time.Second)
	})
	snapEach(t, "edge-held", pageSnapshot, view, func(tt *ui.Tester) {
		k.app.edge.rest(0)
		settle(tt)
		at := (&cardRig{r.t, k.app, tt}).edgeAt()
		tt.Press(at, 0)
		tt.MoveTo(ui.Point{X: at.X + 380, Y: at.Y})
	})
}
