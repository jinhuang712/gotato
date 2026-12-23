package window

import (
	"fmt"
	"image"
	"image/draw"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"

	"github.com/jinhuang712/gotato/harness/contract"
)

// tallHeight is the height of a window that shows a whole sample Run.
const tallHeight = 1200

// The steps of the motion tests: a moment inside an animation, and one
// after every animation ended.
const (
	midway = 80 * time.Millisecond
	ended  = 400 * time.Millisecond
)

// sampleUntil feeds the sample Run to an open conversation up to the Event
// stop reports true for, and returns the Events that follow it.
func (r *rig) sampleUntil(stop func(e core.Event) bool) []core.Event {
	r.t.Helper()
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	r.tt.Frame()
	events := sampleEvents(r.t)
	for i, e := range events {
		r.feed(e)
		if stop(e) {
			return events[i+1:]
		}
	}
	r.t.Fatal("the sample Run has no such Event")
	return nil
}

// isReply reports whether an Event starts the sample Run's written reply.
func isReply(e core.Event) bool {
	d, ok := e.(core.TextDelta)
	return ok && d.Text != ""
}

// lastToolResult reports whether an Event commits the sample Run's last
// tool result, the moment before the model writes its reply.
func lastToolResult(e core.Event) bool {
	c, ok := e.(core.ToolResultCommitted)
	return ok && c.CallID == "c6"
}

// rows copies the rows of the frame between two heights, in DIPs.
func rows(tt *ui.Tester, top, bottom float32) *image.RGBA {
	img := tt.Image()
	s := float32(img.Bounds().Dx()) / rigWidth
	cut := image.NewRGBA(image.Rect(0, 0, img.Bounds().Dx(), int(bottom*s)-int(top*s)))
	draw.Draw(cut, cut.Bounds(), img, image.Pt(0, int(top*s)), draw.Src)
	return cut
}

// same reports whether two cuts hold the same pixels.
func same(a, b *image.RGBA) bool {
	if a.Bounds().Size() != b.Bounds().Size() {
		return false
	}
	for y := range a.Bounds().Dy() {
		for x := range a.Bounds().Dx() {
			if a.RGBAAt(a.Bounds().Min.X+x, a.Bounds().Min.Y+y) != b.RGBAAt(b.Bounds().Min.X+x, b.Bounds().Min.Y+y) {
				return false
			}
		}
	}
	return true
}

// place is where a text shows, in DIPs from the top of the window.
func place(t *testing.T, tt *ui.Tester, text string) float32 {
	t.Helper()
	r, ok := tt.Find(text)
	if !ok {
		t.Fatalf("the window does not show %q: %q", text, tt.Texts())
	}
	return r.Y
}

// A reply shows each piece the moment it arrives, and shows no pixel moved
// when it settles. The window is tall enough that the reply never scrolls.
func TestAReplyShowsAsItArrivesAndSettlesInPlace(t *testing.T) {
	r := newRig(t)
	r.alone()
	r.tt.SetScale(snapScale)
	r.tt.Resize(rigWidth, tallHeight)
	rest := r.sampleUntil(lastToolResult)
	f := newFilm(t, r.tt, "reply-streams", ui.Rect{X: sidebarWidth, W: rigWidth - sidebarWidth, H: rigHeight / 2})
	for _, e := range rest {
		d, ok := e.(core.TextDelta)
		if !ok {
			if _, ended := e.(core.ReplyEnded); ended {
				break
			}
			r.feed(e)
			continue
		}
		shown := rows(r.tt, 0, tallHeight)
		for _, part := range []string{d.Text[:30], d.Text[30:60]} {
			piece := d
			piece.Text = part
			r.feed(piece)
			f.shoot()
			now := rows(r.tt, 0, tallHeight)
			if same(shown, now) {
				t.Fatalf("%q did not show as it arrived: %q", part, r.tt.Texts())
			}
			shown = now
		}
		piece := d
		piece.Text = d.Text[60:]
		r.feed(piece)
	}
	settle(r.tt)
	f.shoot()
	bottom := place(t, r.tt, "The composer no longer reads the Session directly.")
	streamed := rows(r.tt, 0, bottom)
	for _, e := range rest {
		if _, ok := e.(core.ReplyEnded); ok {
			r.feed(e)
		}
	}
	f.shoot()
	f.save()
	if !same(streamed, rows(r.tt, 0, bottom)) {
		t.Error("the reply moved when it settled")
	}
}

// Work folds away as the reply starts, and a person who scrolled up keeps
// their place: the line at the top of the view stays where it was.
func TestWorkFoldingAwayHoldsTheReadersPlace(t *testing.T) {
	r := newRig(t)
	r.tt.Resize(rigWidth, shortHeight)
	rest := r.sampleUntil(lastToolResult)
	r.tt.Advance(ended)
	r.tt.Scroll(ui.Point{X: rigWidth/2 + sidebarWidth/2, Y: headerHeight + scrollUp}, 0, -scrollUp)
	r.tt.Advance(ended)
	if r.app.convs.byID["s1"].view.list.AtEnd() {
		t.Fatal("the view did not scroll up")
	}
	top := place(t, r.tt, "Split chat.go so the window only draws. Keep the tests green.")
	f := newFilm(t, r.tt, "work-folds", ui.Rect{})
	for _, e := range rest {
		r.feed(e)
		f.shoot()
		if isReply(e) {
			break
		}
	}
	f.roll(filmFrames)
	f.save()
	if got := place(t, r.tt, "Split chat.go so the window only draws. Keep the tests green."); got != top {
		t.Errorf("the person's message moved from %v to %v as the work folded", top, got)
	}
}

// The heights of a short window, and how far a test scrolls up, in DIPs,
// and how many frames a strip rolls after what it films.
const (
	shortHeight = 360
	scrollUp    = 60
	filmFrames  = 16
)

// A sent message that stands at the top of the view stays there as the
// progress card comes over the composer and takes room from the stream
// frame by frame.
func TestAMessageKeepsItsPlaceAsACardGrowsOverTheComposer(t *testing.T) {
	r := newRig(t)
	r.alone()
	rest := r.sampleUntil(func(e core.Event) bool {
		_, ok := e.(core.ReasoningDelta)
		return ok
	})
	settle(r.tt)
	v := r.app.convs.byID["s1"].view
	if y, ok := v.under(v.cv.place.top.Peek()); !ok || y != 0 {
		t.Fatalf("the message is %v under the top of the view, want 0", y)
	}
	stays := func(when string) {
		t.Helper()
		if y, _ := v.under(v.cv.place.top.Peek()); y < -1 || y > 1 {
			t.Fatalf("%s: the message is %.1f under the top of the view as the card grows, want 0", when, y)
		}
	}
	for _, e := range rest {
		r.feed(e)
		stays(fmt.Sprintf("after %T", e))
		if s, ok := e.(core.ToolStarted); ok && s.CallID == "c2" {
			break
		}
	}
	for frame := range pulseSteps * 4 {
		r.tt.Advance(time.Second / 60)
		stays(fmt.Sprintf("frame %d", frame))
	}
}

// A fold opens and closes over its time, so what is under it moves there
// rather than jumps, and the line clicked stays under the pointer.
func TestAFoldOpensOverItsTime(t *testing.T) {
	r := newRig(t)
	r.tt.Resize(rigWidth, tallHeight)
	rest := r.sampleUntil(lastToolResult)
	for _, e := range rest {
		r.feed(e)
	}
	// The card of the progress opens over the composer on a spring, which
	// rests later than a fold.
	settle(r.tt)
	below := "The window now only draws. Session state moved to session.go, and chat.go went from 310 lines to 192."
	closed := place(t, r.tt, below)
	clicked := place(t, r.tt, "Worked")
	if err := r.tt.Click("Worked"); err != nil {
		t.Fatal(err)
	}
	f := newFilm(t, r.tt, "fold-opens", ui.Rect{X: sidebarWidth, W: rigWidth - sidebarWidth, H: rigHeight / 2})
	f.roll(filmFrames)
	f.save()
	open := place(t, r.tt, below)
	if open-closed < toolRow {
		t.Fatalf("the reply moved %v as the work opened", open-closed)
	}
	if err := r.tt.Click("Worked"); err != nil {
		t.Fatal(err)
	}
	r.tt.Advance(midway)
	if mid := place(t, r.tt, below); mid <= closed || mid >= open {
		t.Errorf("midway through closing the reply is at %v, not between %v and %v", mid, closed, open)
	}
	if got := place(t, r.tt, "Worked"); got != clicked {
		t.Errorf("the line clicked moved from %v to %v", clicked, got)
	}
	r.tt.Advance(ended)
	if got := place(t, r.tt, below); got != closed {
		t.Errorf("the work closed with the reply at %v, not %v", got, closed)
	}
}

// The live line of a Run pulses without making an element: a second of it
// creates no node, and the line still changes from step to step.
func TestTheLiveLinePulsesWithoutMakingElements(t *testing.T) {
	r := newRig(t)
	r.alone()
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task", Running: true}})
	r.running()
	word, ok := r.tt.Find("Working")
	if !ok {
		t.Fatalf("the window does not show the live line: %q", r.tt.Texts())
	}
	before, looks := r.tt.Stats(), 0
	last := rows(r.tt, word.Y, word.Y+word.H)
	for range pulseSteps {
		r.tt.Advance(time.Second / pulseSteps)
		now := rows(r.tt, word.Y, word.Y+word.H)
		if !same(now, last) {
			looks++
		}
		last = now
	}
	after := r.tt.Stats()
	t.Logf("a second of the live line: %d frames, %d nodes made, %d bindings run, %d of %d steps changed it",
		after.Frames-before.Frames, after.Made-before.Made, after.Bindings-before.Bindings, looks, pulseSteps)
	if after.Made != before.Made {
		t.Errorf("a second of the live line made %d nodes", after.Made-before.Made)
	}
	if looks < pulseSteps/2 {
		t.Errorf("the live line changed in %d of %d steps", looks, pulseSteps)
	}
}

// pulseSteps is how many steps a second of the live line is looked at in.
const pulseSteps = 10

// Hiding the sidebar slides it away over its time: midway the header's
// first button is between where it was and where it goes, and the same
// toggle brings the sidebar back.
func TestTheSidebarSlides(t *testing.T) {
	r := newRig(t)
	toggle := func() float32 {
		at, ok := r.tt.Find("Toggle sidebar")
		if !ok {
			t.Fatal("the header has no sidebar toggle")
		}
		return at.X
	}
	shown := toggle()
	f := newFilm(t, r.tt, "sidebar", ui.Rect{W: rigWidth, H: headerHeight * 3})
	if err := r.tt.Click("Toggle sidebar"); err != nil {
		t.Fatal(err)
	}
	r.tt.Advance(midway)
	f.shoot()
	mid := toggle()
	f.roll(filmFrames)
	f.save()
	if hidden := toggle(); !(hidden < mid && mid < shown) {
		t.Errorf("the toggle went from %v through %v to %v", shown, mid, hidden)
	}
	if err := r.tt.Click("Toggle sidebar"); err != nil {
		t.Fatal(err)
	}
	r.tt.Advance(ended)
	if toggle() != shown {
		t.Error("the sidebar did not come back")
	}
}

// The first message carries the composer from the middle of a new
// conversation to the foot of the pane, through the places between.
func TestTheComposerMovesToTheFoot(t *testing.T) {
	r := newRig(t)
	f := newFilm(t, r.tt, "composer-moves", ui.Rect{X: sidebarWidth, W: rigWidth - sidebarWidth, H: rigHeight})
	middle := place(t, r.tt, "model-a")
	r.say("hello", 0)
	r.pump("the conversation opens", func() bool { return r.app.convs.selected.Peek() == "s1" })
	r.tt.Advance(midway)
	f.shoot()
	between := place(t, r.tt, "model-a")
	f.roll(filmFrames)
	f.save()
	if foot := place(t, r.tt, "model-a"); !(middle < between && between < foot) {
		t.Errorf("the composer went from %v through %v to %v", middle, between, foot)
	}
}

// A button answers the pointer at once: a ground under it, and one step
// stronger while it presses.
func TestAButtonAnswersHoverAndPress(t *testing.T) {
	r := newRig(t)
	at, ok := r.tt.Find("model-a")
	if !ok {
		t.Fatal("the composer shows no model")
	}
	f := newFilm(t, r.tt, "button", ui.Rect{X: at.X - padControl*2, Y: at.Y - padControl, W: selectorWidth, H: controlHeight * 2})
	corner := func() *image.RGBA { return rows(r.tt, at.Y-padControl/2, at.Y-padControl/2+1) }
	pt := ui.Point{X: at.X, Y: at.Y}
	rest := corner()
	f.shoot()
	r.tt.MoveTo(pt)
	r.tt.Frame()
	f.shoot()
	hover := corner()
	r.tt.Press(pt, 0)
	r.tt.Frame()
	f.shoot()
	pressed := corner()
	r.tt.Release(pt)
	r.tt.Advance(ended)
	f.shoot()
	f.save()
	if same(rest, hover) || same(hover, pressed) {
		t.Error("the button does not answer hover and press, each with its own ground")
	}
}

// The effort menu opens from its button over its time, and closes back into
// it as an effort is picked.
func TestTheEffortMenuOpensAndClosesOnAPick(t *testing.T) {
	r := newRig(t)
	at, _ := r.tt.Find("High")
	f := newFilm(t, r.tt, "efforts", ui.Rect{X: at.X - padControl*3, Y: at.Y - padControl, W: effortWidth + panelGap*4, H: rigHeight / 3})
	if err := r.tt.Click("High"); err != nil {
		t.Fatal(err)
	}
	f.roll(filmFrames / 2)
	if err := r.tt.Click("Low"); err != nil {
		t.Fatal(err)
	}
	f.roll(filmFrames / 2)
	f.save()
	if r.app.picker.effortOpen.Peek() || r.app.picker.pickedEffort.Peek() != "low" {
		t.Errorf("the menu is open %v with the effort %q", r.app.picker.effortOpen.Peek(), r.app.picker.pickedEffort.Peek())
	}
}

// The effort's button keeps to the model's name as the name takes another
// width, so that it never crosses it, and fades away as a model that takes
// no effort is picked.
func TestTheEffortButtonKeepsToTheNameAndFades(t *testing.T) {
	r := newRig(t)
	c := r.app.catalog.Peek()
	long := "A model with a much longer name"
	c.Models = append(c.Models, contract.ModelInfo{ID: "model-c", Name: long, Efforts: []string{"low", "high"}})
	r.app.catalog.hear(c)
	r.tt.Frame()
	at, _ := r.tt.Find("High")
	f := newFilm(t, r.tt, "effort-fades", ui.Rect{X: at.X - selectorWidth, Y: at.Y - controlHeight, W: selectorWidth * 2, H: controlHeight * 2})
	r.app.picker.pickedModel.Set("model-c")
	r.tt.Advance(midway)
	f.shoot()
	name, _ := r.tt.Find(long)
	if effort, ok := r.tt.Find("High"); !ok || effort.X < name.X+name.W {
		t.Errorf("midway the effort at %v crosses the name, which ends at %v", effort.X, name.X+name.W)
	}
	f.roll(filmFrames / 2)
	footer := func() *image.RGBA {
		y := place(t, r.tt, "model-b")
		return rows(r.tt, y, y+controlHeight/2)
	}
	r.app.picker.pickedModel.Set("model-b")
	r.tt.Advance(midway)
	f.shoot()
	fading := footer()
	f.roll(filmFrames / 2)
	f.save()
	if same(fading, footer()) {
		t.Error("the effort was gone at once, where it fades")
	}
}
