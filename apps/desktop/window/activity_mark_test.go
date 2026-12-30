package window

import (
	"bytes"
	"image"
	"image/color"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	// markScale is the scale the marks are drawn at.
	markScale = 2
	// logoLabel and logoSide are the name of the sidebar's one logo and its
	// side, in points.
	logoLabel = "Gotato"
	logoSide  = 15
	// brandTop is the top of the wordmark, which stands in the foot of the
	// strip that drags the window.
	brandTop = headerHeight - 6
	// markStep is long enough for the logo to reach another of its frames.
	markStep = 125 * time.Millisecond
)

// markScene is the whole window, offscreen, with two conversations of one
// folder in its sidebar.
type markScene struct {
	t  *testing.T
	a  *App
	tt *ui.Tester
}

func newMarkScene(t *testing.T) *markScene {
	t.Helper()
	a := sideApp(nil, tracking())
	s := &markScene{t: t, a: a}
	s.tt = ui.NewTesterWith(a.View, sideSnapWidth, sideSnapHeight, ui.TesterOptions{Now: time.Unix(0, 0)})
	s.tt.SetScale(markScale)
	s.tt.SetFocused(false)
	s.run(false, false)
	s.tt.Advance(sceneTurn)
	return s
}

// markTitles are the titles of the scene's conversations.
var markTitles = [2]string{"Sort the invoices", "Fix the login page"}

// run lists the two conversations with their current states.
func (s *markScene) run(running ...bool) {
	var list []contract.SessionInfo
	for i, title := range markTitles {
		list = append(list, contract.SessionInfo{ID: title, Title: title, Workspace: s.a.workspace.Peek(),
			UpdatedAt: fixedNow.Add(-time.Duration(i+1) * time.Hour), Running: running[i]})
	}
	s.a.convs.sessions.hear(list)
	settle(s.tt)
}

// moved moves the clock on and returns the part of the sidebar that changed,
// in pixels, which is empty while everything holds still.
func (s *markScene) moved() image.Rectangle {
	before := s.tt.Image()
	s.tt.Advance(markStep)
	after := s.tt.Image()
	var changed image.Rectangle
	for y := range sideSnapHeight * markScale {
		from, to := before.PixOffset(0, y), before.PixOffset(sidebarWidth*markScale, y)
		if bytes.Equal(before.Pix[from:to], after.Pix[from:to]) {
			continue
		}
		for x := range sidebarWidth * markScale {
			if before.RGBAAt(x, y) != after.RGBAAt(x, y) {
				changed = changed.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return changed
}

// onlyLogoMoves checks that the logo moves and nothing else of the sidebar.
func (s *markScene) onlyLogoMoves(when string) {
	s.t.Helper()
	at := boxOf(s.t, s.tt, logoLabel)
	logo := image.Rect(int(at.X*markScale), int(at.Y*markScale), int((at.X+at.W)*markScale), int((at.Y+at.H)*markScale))
	if got := s.moved(); got.Empty() || !got.In(logo) {
		s.t.Errorf("%s: %v changed, want a part of the logo at %v", when, got, logo)
	}
}

// holdsStill checks that nothing of the sidebar moves.
func (s *markScene) holdsStill(when string) {
	s.t.Helper()
	before := s.tt.Stats()
	s.tt.Advance(2 * markStep)
	if frames := s.tt.Stats().Frames - before.Frames; frames != 0 {
		s.t.Errorf("%s: drew %d frames while idle", when, frames)
	}
}

// inkAt is the color drawn at a point of the window.
func (s *markScene) inkAt(x, y float32) color.RGBA {
	return s.tt.Image().RGBAAt(int(x*markScale), int(y*markScale))
}

// inkIn is the box of what is drawn over the ground of a part of the window,
// whose top left corner has to be bare.
func (s *markScene) inkIn(x0, y0, x1, y1 float32) ui.Rect {
	img := s.tt.Image()
	part := image.Rect(int(x0*markScale), int(y0*markScale), int(x1*markScale), int(y1*markScale))
	ground := img.RGBAAt(part.Min.X, part.Min.Y)
	var ink image.Rectangle
	for y := part.Min.Y; y < part.Max.Y; y++ {
		for x := part.Min.X; x < part.Max.X; x++ {
			if at := img.RGBAAt(x, y); max(at.G, ground.G)-min(at.G, ground.G) > 30 {
				ink = ink.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return ui.Rect{X: float32(ink.Min.X) / markScale, Y: float32(ink.Min.Y) / markScale,
		W: float32(ink.Dx()) / markScale, H: float32(ink.Dy()) / markScale}
}

// Measure the whole G, including the three squares in its bottom row.
// Only the lowercase g descends below the G, the two o's and the period.
func TestBrandStandsOnOneBaseline(t *testing.T) {
	s := newMarkScene(t)
	logo := boxOf(t, s.tt, logoLabel)
	blue := color.RGBA{G: 0xad, B: 0xd8, A: 0xff}
	const (
		unit    = float32(wordmarkHeight) / 75
		labelX  = sidePad + rowPad + iconSize + gapLoose
		origin  = labelX + (115-107.75)*unit
		firstX  = origin + 64*unit
		oX      = origin + 211*unit
		periodX = oX + 33*unit
	)
	for _, dark := range []bool{false, true} {
		for _, scale := range []float32{1, 2} {
			s.tt.SetDark(dark)
			s.tt.SetScale(scale)
			settle(s.tt)
			img := s.tt.Image()
			ground := img.RGBAAt(int(sidePad*scale), int(headerHeight*scale))
			// ink is the box of what is drawn between two columns, in pixels.
			ink := func(x0, x1 float32) image.Rectangle {
				var box image.Rectangle
				for y := int((brandTop - 1) * scale); y < int((headerHeight+controlHeight)*scale); y++ {
					for x := int(x0 * scale); x < int(x1*scale); x++ {
						if img.RGBAAt(x, y) != ground {
							box = box.Union(image.Rect(x, y, x+1, y+1))
						}
					}
				}
				return box
			}
			grid := ink(logo.X, logo.X+logo.W)
			// Use the solid part of each round cap. At 1× its antialiased
			// fringe extends into the pixel above the grid.
			for _, stem := range []float32{98, 173} {
				x, top := int((origin+stem*unit)*scale), grid.Min.Y
				if (img.RGBAAt(x, top).R > 127) != dark || (img.RGBAAt(x, top-1).R > 127) == dark {
					t.Errorf("dark %v at %gx: the t at %d should start at %d with the G", dark, scale, x, top)
				}
			}
			first, last := ink(firstX-1, firstX+1), ink(oX-1, oX+1)
			period := ink(periodX-2, periodX+3)
			if first.Max.Y != grid.Max.Y || last.Max.Y != grid.Max.Y || period.Max.Y != grid.Max.Y {
				t.Errorf("dark %v at %gx: the two o's and period end at %d, %d, %d, want %d at the bottom of the G",
					dark, scale, first.Max.Y, last.Max.Y, period.Max.Y, grid.Max.Y)
			}
			// The letters follow the theme even though the period stays blue.
			if stroke := img.RGBAAt(int(oX*scale), last.Max.Y-2); (stroke.R > 127) != dark {
				t.Errorf("dark %v at %gx: unexpected letter color %v on %v", dark, scale, stroke, ground)
			}
			if got := img.RGBAAt(int(periodX*scale), period.Max.Y-period.Dy()/2); got != blue || period.Dx() != period.Dy() {
				t.Errorf("dark %v at %gx: the period is %v at %v, want it round and %v", dark, scale, got, period, blue)
			}
		}
	}
}

// The logo has the column of the action icons and the wordmark that of their
// labels, on one line that reaches into the title bar without moving them.
func TestBrandLinesUpWithTheActions(t *testing.T) {
	s := newMarkScene(t)
	const labelX = sidePad + rowPad + iconSize + gapLoose
	logo, next := boxOf(s.t, s.tt, logoLabel), boxOf(s.t, s.tt, "New conversation")
	for _, dark := range []bool{false, true} {
		s.tt.SetDark(dark)
		settle(s.tt)
		word := s.inkIn(labelX-gapLoose/2, brandTop-1, labelX+2*wordmarkWidth, headerHeight+controlHeight)
		label := s.inkIn(labelX-gapLoose/2, next.Y, labelX+wordmarkWidth, next.Y+next.H)
		if off := word.X - label.X; off < -1 || off > 1 || word.X < labelX || word.X+word.W > labelX+wordmarkWidth {
			t.Errorf("dark %v: the wordmark at %v should start with the label at %v", dark, word, label)
		}
		if word.Y+word.H <= logo.Y+logo.H || word.Y+word.H >= next.Y {
			t.Errorf("dark %v: the g in %v should extend below %v and stop above %v", dark, word, logo, next)
		}
	}
	if logo.Y != brandTop+0.5 {
		t.Errorf("the logo is at %v, want its top at %v", logo, brandTop+0.5)
	}
	const middle = headerHeight + controlHeight + sideRowGap + rowHeight/2
	if off := next.Y + next.H/2 - middle; off < -0.1 || off > 0.1 {
		t.Errorf("New conversation at %v moved, want its middle at %v", next, middle)
	}
}

// The part of the brand in the title bar still drags the window.
func TestBrandLetsTheTitleBarDrag(t *testing.T) {
	s := newMarkScene(t)
	logo := boxOf(t, s.tt, logoLabel)
	for i, x := range []float32{logo.X + logo.W/2, logo.X + logo.W + gapLoose + wordmarkWidth/2} {
		at := ui.Point{X: x, Y: headerHeight - 1}
		s.tt.PressButton(at, 0, 1)
		s.tt.ReleaseButton(at, 0)
		if n := s.tt.WindowDrags(); n != i+1 || !s.tt.DragRegionAt(at) {
			t.Errorf("%d drags after a press at %v, want %d in a drag region", n, at, i+1)
		}
	}
}

// A background pixel must separate the three top cells even at 1×.
func TestLogoKeepsItsGrid(t *testing.T) {
	s := newMarkScene(t)
	for _, scale := range []float32{1, 2} {
		s.tt.SetScale(scale)
		settle(s.tt)
		at, img := boxOf(t, s.tt, logoLabel), s.tt.Image()
		x, y := int(at.X*scale), int((at.Y+1.5)*scale)
		ground := img.RGBAAt(x, y)
		cells, inside := 0, false
		for i := range int(at.W * scale) {
			on := img.RGBAAt(x+i, y) != ground
			if on && !inside {
				cells++
			}
			inside = on
		}
		if cells != 3 {
			t.Errorf("at %gx got %d cells in top row, want 3", scale, cells)
		}
	}
}

// The logo is the one thing of the sidebar that moves while conversations
// run, and it moves by painting alone.
func TestActivityMarksPaintWithoutLayingOut(t *testing.T) {
	s := newMarkScene(t)
	s.run(true, true)
	stats := s.tt.Stats()
	s.onlyLogoMoves("two Runs")
	later := s.tt.Stats()
	if later.Measured != stats.Measured || later.Arranged != stats.Arranged || later.Made != stats.Made || later.Bindings != stats.Bindings {
		t.Errorf("motion ran layout or bindings: %+v -> %+v", stats, later)
	}
}

// One logo stands over New conversation, at one place however many
// conversations run, and rests once the last of them ends.
func TestActivityMarksFollowEveryRun(t *testing.T) {
	s := newMarkScene(t)
	home := boxOf(s.t, s.tt, logoLabel)
	const iconCenter = sidePad + rowPad + iconSize/2.0
	center := home.X + home.W/2
	if center < iconCenter-0.5 || center > iconCenter+0.5 || home.W != logoSide || home.H != logoSide {
		t.Errorf("the logo at %v should be a %v pt square in the column of the action icons", home, logoSide)
	}
	if next := boxOf(s.t, s.tt, "New conversation"); home.Y < brandTop || home.Y+home.H > next.Y {
		t.Errorf("the logo at %v is not between the top of the brand and New conversation at %v", home, next)
	}
	s.holdsStill("no Run yet")
	for _, step := range []struct {
		name          string
		first, second bool
		marks         int
	}{
		{"one Run", true, false, 1},
		{"two Runs", true, true, 2},
		{"the first Run ended", false, true, 1},
		{"the last Run ended", false, false, 0},
	} {
		s.run(step.first, step.second)
		if n := countText(s.tt.Texts(), logoLabel); n != 1 || boxOf(s.t, s.tt, logoLabel) != home {
			t.Errorf("%s: %d logos, the first at %v, want one at %v", step.name, n, boxOf(s.t, s.tt, logoLabel), home)
		}
		if n := countText(s.tt.Texts(), cardSigns[cardRunning].name); n != step.marks {
			t.Errorf("%s: %d running marks, want %d", step.name, n, step.marks)
		}
		if step.marks == 0 {
			s.holdsStill(step.name)
			continue
		}
		s.onlyLogoMoves(step.name)
	}
}

// The mark of each Run is a still icon in the running ink, on its row and on
// the line of its folded folder, and less motion stills the logo too.
func TestActivityMarksInEachLook(t *testing.T) {
	s := newMarkScene(t)
	s.run(true, true)
	running := cardSigns[cardRunning].name
	for _, look := range []struct {
		name string
		dark bool
		ink  color.RGBA
	}{
		{"light", false, color.RGBA{R: 0x4b, G: 0x68, B: 0x89, A: 0xff}},
		{"dark", true, color.RGBA{R: 0x96, G: 0xb4, B: 0xd9, A: 0xff}},
	} {
		s.tt.SetDark(look.dark)
		settle(s.tt)
		for _, title := range markTitles {
			at := boxOf(s.t, s.tt, title)
			if got := s.inkAt(at.X-headGap-headIcon/2, at.Y+at.H/2); got != look.ink {
				t.Errorf("%s: the mark of %q is %v in its middle, want %v", look.name, title, got, look.ink)
			}
		}
		for _, folded := range []bool{false, true} {
			if folded {
				s.a.side.toggleFold(s.a.workspace.Peek())
				settle(s.tt)
			}
			mark := boxOf(s.t, s.tt, running)
			if n := countText(s.tt.Texts(), running); n != len(markTitles) || mark.W != headIcon || mark.H != headIcon {
				t.Errorf("%s, folded %v: %d running marks, the first %v, want two of %v", look.name, folded, n, mark, headIcon)
			}
			if got := s.inkAt(mark.X+mark.W/2, mark.Y+mark.H/2); got != look.ink {
				t.Errorf("%s, folded %v: the mark is %v in its middle, want %v", look.name, folded, got, look.ink)
			}
			s.onlyLogoMoves(look.name)
			s.tt.SetReduceMotion(true)
			settle(s.tt)
			s.holdsStill(look.name + " with less motion")
			s.tt.SetReduceMotion(false)
			settle(s.tt)
		}
		s.a.side.toggleFold(s.a.workspace.Peek())
		settle(s.tt)
	}
}

// The line of a Run names what it does at one place, sets no timer without a
// start time, and says none: a made-up zero would imply that it just began.
func TestActivityMarksLeaveWorkingAlone(t *testing.T) {
	a := App{}
	cv := newConversation("s1", func() {})
	cv.state().Apply(core.RunStarted{})
	tt := ui.NewTester(func() { a.working(cv, func() streamRow { return streamRow{} }) }, 160, 48)
	for _, step := range []struct {
		word   string
		events []core.Event
	}{
		{wordWorking, nil},
		{wordWorking, []core.Event{core.CompactionStarted{}}},
		{wordWaiting, []core.Event{core.CompactionFailed{}, core.ModelRetried{RunID: "run", Attempt: 1, WaitMS: 43_000}}},
	} {
		for _, e := range step.events {
			cv.state().Apply(e)
		}
		cv.live.Notify()
		tt.Advance(markStep)
		if texts := tt.Texts(); !slices.Equal(texts, []string{step.word}) {
			t.Errorf("without a start time the line says %q, want %q alone", texts, step.word)
		}
		if at, _ := tt.Find(step.word); at.X != 0 || tt.Timers() != 0 {
			t.Errorf("%s stands at %v with %d timers, want the line's start and none", step.word, at, tt.Timers())
		}
	}
}
