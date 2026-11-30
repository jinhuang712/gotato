package window

import (
	"image"
	"image/draw"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/gotato"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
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
func (r *rig) sampleUntil(stop func(e gotato.Event) bool) []gotato.Event {
	r.t.Helper()
	r.app.sessions = []contract.SessionInfo{{ID: "s1", Title: "A task"}}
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
func isReply(e gotato.Event) bool {
	d, ok := e.(gotato.TextDelta)
	return ok && d.Text != ""
}

// lastToolResult reports whether an Event commits the sample Run's last
// tool result, the moment before the model writes its reply.
func lastToolResult(e gotato.Event) bool {
	c, ok := e.(gotato.ToolResultCommitted)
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
	for y := 0; y < a.Bounds().Dy(); y++ {
		for x := 0; x < a.Bounds().Dx(); x++ {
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
	r.tt.SetScale(snapScale)
	r.tt.SetSize(rigWidth, tallHeight)
	rest := r.sampleUntil(lastToolResult)
	f := newFilm(t, r.tt, "reply-streams", ui.Rect{X: sidebarWidth, W: rigWidth - sidebarWidth, H: rigHeight / 2})
	for _, e := range rest {
		d, ok := e.(gotato.TextDelta)
		if !ok {
			if _, ended := e.(gotato.ReplyEnded); ended {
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
	r.tt.Advance(ended)
	f.shoot()
	bottom := place(t, r.tt, "The composer no longer reads the Session directly.")
	streamed := rows(r.tt, 0, bottom)
	for _, e := range rest {
		if _, ok := e.(gotato.ReplyEnded); ok {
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
	r.tt.SetSize(rigWidth, shortHeight)
	rest := r.sampleUntil(lastToolResult)
	r.tt.Advance(ended)
	r.tt.Scroll(rigWidth/2+sidebarWidth/2, headerHeight+scrollUp, 0, -scrollUp)
	r.tt.Advance(ended)
	if r.app.convs["s1"].list.AtEnd() {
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
	shortHeight = 440
	scrollUp    = 60
	filmFrames  = 16
)

// A fold opens and closes over its time, so what is under it moves there
// rather than jumps, and the line clicked stays under the pointer.
func TestAFoldOpensOverItsTime(t *testing.T) {
	r := newRig(t)
	r.tt.SetSize(rigWidth, tallHeight)
	rest := r.sampleUntil(lastToolResult)
	for _, e := range rest {
		r.feed(e)
	}
	r.tt.Advance(ended)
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

// The live line of a Run pulses without building the view: a second of it
// builds the view at most for the seconds it shows, and the line still
// changes from step to step.
func TestTheLiveLinePulsesWithoutBuildingTheView(t *testing.T) {
	r := newRig(t)
	r.app.sessions = []contract.SessionInfo{{ID: "s1", Title: "A task", Running: true}}
	r.running()
	word, ok := r.tt.Find("Working")
	if !ok {
		t.Fatalf("the window does not show the live line: %q", r.tt.Texts())
	}
	builds, looks := r.builds, 0
	last := rows(r.tt, word.Y, word.Y+word.H)
	for range pulseSteps {
		r.tt.Advance(time.Second / pulseSteps)
		now := rows(r.tt, word.Y, word.Y+word.H)
		if !same(now, last) {
			looks++
		}
		last = now
	}
	builds = r.builds - builds
	t.Logf("a second of the live line: %d builds, %d of %d steps changed it", builds, looks, pulseSteps)
	if builds > liveBuilds {
		t.Errorf("a second of the live line built the view %d times", builds)
	}
	if looks < pulseSteps/2 {
		t.Errorf("the live line changed in %d of %d steps", looks, pulseSteps)
	}
}

// pulseSteps is how many steps a second of the live line is looked at in,
// and liveBuilds the most that second may build the view: once for the
// seconds it shows, and once for a second that rounds.
const (
	pulseSteps = 10
	liveBuilds = 2
)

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
	r.pump("the conversation opens", func() bool { return r.app.selected == "s1" })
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
	rest := corner()
	f.shoot()
	r.tt.Move(at.X, at.Y)
	r.tt.Frame()
	f.shoot()
	hover := corner()
	r.tt.Press(at.X, at.Y)
	r.tt.Frame()
	f.shoot()
	pressed := corner()
	r.tt.Release(at.X, at.Y)
	r.tt.Advance(ended)
	f.shoot()
	f.save()
	if same(rest, hover) || same(hover, pressed) {
		t.Error("the button does not answer hover and press, each with its own ground")
	}
}

// The model panel opens from its button over its time, and the effort's
// thumb slides to the effort chosen.
func TestThePanelOpensAndTheThumbSlides(t *testing.T) {
	r := newRig(t)
	at, _ := r.tt.Find("model-a")
	f := newFilm(t, r.tt, "panel", ui.Rect{X: at.X - padControl*3, Y: at.Y - padControl, W: selectorWidth + panelGap*4, H: rigHeight / 3})
	if err := r.tt.Click("model-a"); err != nil {
		t.Fatal(err)
	}
	f.roll(filmFrames / 2)
	if err := r.tt.Click("Low"); err != nil {
		t.Fatal(err)
	}
	f.roll(filmFrames / 2)
	r.tt.Key(0, ui.KeyEscape)
	f.roll(filmFrames / 2)
	f.save()
	if r.app.modelOpen || r.app.pickedEffort != "low" {
		t.Errorf("the panel is open %v with the effort %q", r.app.modelOpen, r.app.pickedEffort)
	}
}
