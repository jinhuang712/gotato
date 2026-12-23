package window

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
)

// The size of the window the Speed view is tested in.
const (
	speedTestWidth  = 1300
	speedTestHeight = 900
)

func recordRig(t *testing.T) *cardRig {
	t.Helper()
	return speedRig(t, speedRecord, speedTestWidth, speedTestHeight)
}

// reads checks what the headings of the two charts say.
func (r *cardRig) reads(rate, delay string) {
	r.t.Helper()
	settle(r.tt)
	for _, want := range []string{"Output speed " + rate, "First token " + delay} {
		if !r.shows(want) {
			r.t.Errorf("no heading %q: %q", want, r.tt.Texts())
		}
	}
}

func (r *cardRig) key(mods ui.Modifiers, key ui.Key) {
	r.tt.Key(mods, key)
	settle(r.tt)
}

// The pointer on either chart updates both headings, and they go back to the
// latest reply as it leaves.
func TestSpeedCursorReadsBothCharts(t *testing.T) {
	r := recordRig(t)
	r.reads("162.7", "1.92")
	r.tt.MoveTo(r.sample(speedRate, 22))
	r.reads("164.7", "1.24")
	r.tt.MoveTo(r.sample(speedDelay, 1))
	r.reads("122.0", "1.56")
	r.tt.MoveTo(ui.Point{X: 5, Y: 5})
	r.reads("162.7", "1.92")
}

// A click pins the cursor, which stays as the pointer moves, until a click on
// the same reply or Escape lets it go.
func TestSpeedCursorPins(t *testing.T) {
	r := recordRig(t)
	at := r.sample(speedRate, 22)
	r.tt.ClickAt(at)
	r.tt.MoveTo(r.sample(speedRate, 1))
	r.reads("164.7", "1.24")
	r.tt.ClickAt(at)
	r.tt.MoveTo(r.sample(speedRate, 1))
	r.reads("122.0", "1.56")
	r.tt.ClickAt(at)
	r.key(0, ui.KeyEscape)
	r.reads("162.7", "1.92")
	if !r.app.panes.showsContext() {
		t.Error("Escape with a pinned cursor collapsed the view")
	}
}

// The arrows move the cursor by reply, also after a click on the axis control,
// and stop at the ends.
func TestSpeedArrowsStepByReply(t *testing.T) {
	r := recordRig(t)
	r.click("By time")
	r.key(0, ui.KeyLeft)
	r.reads("198.1", "1.69")
	r.key(0, ui.KeyRight)
	r.key(0, ui.KeyRight)
	r.reads("162.7", "1.92")
	r.tt.ClickAt(r.gapPoint(11))
	r.reads(notKnown, notKnown)
	r.key(0, ui.KeyLeft)
	r.reads("151.6", "1.19")
}

// A gap reads as a dash on both charts and says its length, by time and by
// reply.
func TestSpeedGapShowsItsLength(t *testing.T) {
	r := recordRig(t)
	between := r.sample(speedRate, 6)
	between.X = (between.X + r.sample(speedRate, 7).X) / 2
	r.tt.MoveTo(between)
	r.reads(notKnown, notKnown)
	if !r.shows("Compaction gap · 8s") {
		t.Errorf("by reply the gap says %q", r.tt.Texts())
	}
	r.click("By time")
	r.tt.MoveTo(r.gapPoint(11))
	r.reads(notKnown, notKnown)
	if !r.shows("Compaction gap · 2m 03s") {
		t.Errorf("by time the gap says %q", r.tt.Texts())
	}
}

// A choice of the time window closes the panel and moves every figure with it.
func TestSpeedPresetWindow(t *testing.T) {
	r := recordRig(t)
	r.click("Time window: All replies")
	r.click("5m")
	want := recordSeries(t).within(speedWindow{minutes: 5})
	for _, text := range []string{"Last 5 min", grouped(len(want.replies())), grouped(int(want.output)), metricText(speedRate, want.average[speedRate]), metricText(speedDelay, want.median[speedDelay])} {
		if !r.shows(text) {
			t.Errorf("the last 5 minutes do not show %q: %q", text, r.tt.Texts())
		}
	}
	if r.shows("Time range") {
		t.Error("the panel stays open after a choice")
	}
}

// openWindow is what the time window covers.
func (r *cardRig) openWindow() string {
	r.t.Helper()
	i := slices.IndexFunc(r.tt.Texts(), func(s string) bool { return len(s) > 13 && s[:13] == "Time window: " })
	if i < 0 {
		r.t.Fatalf("no time window: %q", r.tt.Texts())
	}
	return r.tt.Texts()[i][13:]
}

// The track selects a range, moves it and resizes it, with the pointer and the
// keys, and a double click or Home gives the whole session back.
func TestSpeedTrack(t *testing.T) {
	r := recordRig(t)
	r.click("Time window: All replies")
	shown := func() timeRange {
		r.t.Helper()
		settle(r.tt)
		return r.trackRange()
	}
	r.tt.Drag(r.track(0.3), r.track(0.6))
	picked := shown()
	session := recordSeries(t).session()
	if near := picked.length().Seconds() / session.length().Seconds(); near < 0.28 || near > 0.32 {
		t.Fatalf("the drag selected %v of the session", near)
	}
	r.tt.Drag(r.track(0.45), r.track(0.55))
	moved := shown()
	if (moved.length()-picked.length()).Abs() > time.Second || !moved.from.After(picked.from) {
		t.Errorf("the range %v moved to %v", picked, moved)
	}
	r.tt.Drag(r.track(0.7), r.track(0.9))
	if wide := shown(); !wide.to.After(moved.to) || !wide.from.Equal(moved.from) {
		t.Errorf("the end handle made %v of %v", wide, moved)
	}
	before := shown()
	r.key(0, ui.KeyLeft)
	if after := shown(); before.from.Sub(after.from) != trackStep || after.length() != before.length() {
		t.Errorf("the left arrow made %v of %v", after, before)
	}
	r.key(ui.Shift, ui.KeyRight)
	if after := shown(); after.from != before.from || after.to != before.to.Add(-trackStep) {
		t.Errorf("Shift and the right arrow made %v of %v", after, before)
	}
	r.key(0, ui.KeyHome)
	if r.openWindow() != "All replies" {
		t.Errorf("Home shows %q", r.openWindow())
	}
	r.tt.Drag(r.track(0.3), r.track(0.6))
	r.tt.ClickCount(r.track(0.45), 2)
	settle(r.tt)
	if r.openWindow() != "All replies" {
		t.Errorf("a double click shows %q", r.openWindow())
	}
}

// A range with no replies says why, and gives the session back.
func TestSpeedEmptyRange(t *testing.T) {
	r := recordRig(t)
	r.click("Time window: All replies")
	r.tt.Drag(r.track(0.83), r.track(0.89))
	settle(r.tt)
	if !r.shows("No samples in this range") || !r.shows("The selected time falls within a compaction gap.") || r.shows("Peak speed") {
		t.Fatalf("the empty range shows %q", r.tt.Texts())
	}
	r.key(0, ui.KeyEscape)
	r.key(0, ui.KeyLeft)
	r.click("Show all replies")
	r.reads("162.7", "1.92")
	if r.openWindow() != "All replies" {
		t.Errorf("the window is %q", r.openWindow())
	}
}

// A toggle takes its line off its own chart, and keeps saying its value.
func TestSpeedReferenceToggles(t *testing.T) {
	r := recordRig(t)
	area := r.chartArea(speedRate)
	at := func() int {
		n := 0
		img := r.tt.Image()
		y := int(area.Y + area.H*(1-plotted(t, speedWindow{}, axisReply).scale[speedRate].At(139.8)))
		ground := img.RGBAAt(int(area.X+area.W)+4, y)
		for x := int(area.X); x < int(area.X+area.W); x++ {
			if img.RGBAAt(x, y) != ground {
				n++
			}
		}
		return n
	}
	on := at()
	r.click("Average Output speed")
	if off := at(); off == on || !r.shows("139.8") {
		t.Errorf("the line paints %d points, and %d without it", on, off)
	}
	if r.tt.Checked("Average Output speed") || !r.tt.Checked("Average First token") {
		t.Error("the toggle of one chart moved the other")
	}
}

// The list of gaps has a row for each. A click on one shows it by time.
func TestSpeedGapList(t *testing.T) {
	r := recordRig(t)
	r.click("Compaction gaps")
	if !r.shows("Between replies") || !r.shows("1m 21s") {
		t.Fatalf("the list shows %q", r.tt.Texts())
	}
	r.click("Gap 07:19:17 – 07:21:20")
	if r.shows("Between replies") || !r.tt.Checked("By time") || !r.shows("Compaction gap · 2m 03s") {
		t.Errorf("the gap shows %q", r.tt.Texts())
	}
	r.reads(notKnown, notKnown)
}

// Escape closes what opened over the charts, then lets the cursor go, and only
// then collapses the view.
func TestSpeedEscapeOrder(t *testing.T) {
	r := recordRig(t)
	r.click("How it’s measured")
	r.tt.ClickAt(r.sample(speedRate, 22))
	r.click("Time window: All replies")
	settle(r.tt)
	for _, step := range []struct {
		gone string
		open bool
	}{{"Time range", true}, {speedNotes[0], true}, {"Output speed 164.7", true}, {"Speed charts", false}} {
		if !r.shows(step.gone) {
			t.Fatalf("%q does not show: %q", step.gone, r.tt.Texts())
		}
		r.key(0, ui.KeyEscape)
		if r.shows(step.gone) || r.app.panes.showsContext() != step.open {
			t.Fatalf("after Escape %q shows %v and the view is open %v", step.gone, r.shows(step.gone), r.app.panes.showsContext())
		}
	}
	r = recordRig(t)
	r.click("Compaction gaps")
	r.key(0, ui.KeyEscape)
	if r.shows("Between replies") || !r.app.panes.showsContext() {
		t.Error("Escape did not close the list alone")
	}
}

// A conversation with a reply whose start is not known offers neither the time
// axis nor a window.
func TestSpeedWithoutTimes(t *testing.T) {
	events := slices.DeleteFunc(speedEvents(speedRecord), func(e core.Event) bool {
		started, ok := e.(core.ReplyStarted)
		return ok && started.Turn == 1
	})
	a, _ := usageAppWith(t, events)
	r := &cardRig{t, a, ui.NewTester(a.View, speedTestWidth, speedTestHeight)}
	a.panes.openInspection(inspectionTarget{card: cardSpeed})
	settle(r.tt)
	_ = r.tt.Click("By time")
	_ = r.tt.Click("Time window: All replies")
	settle(r.tt)
	if r.tt.Checked("By time") || r.shows("Time range") || !r.shows("67") {
		t.Errorf("the view shows %q", r.tt.Texts())
	}
	r.tt.MoveTo(r.sample(speedRate, 1))
	r.reads(notKnown, notKnown)
	if err := r.tt.Click("Gap 07:19:17 – 07:21:20"); err == nil {
		t.Error("gaps with no times have a list")
	}
}

// A reply that streams changes nothing until it ends, and then the full session
// grows by it.
func TestSpeedFollowsReplies(t *testing.T) {
	events := speedEvents(speedRecord)
	split := slices.IndexFunc(events, func(e core.Event) bool {
		ended, ok := e.(core.ReplyEnded)
		return ok && ended.Turn == 67
	})
	a, cv := usageAppWith(t, events[:split])
	r := &cardRig{t, a, ui.NewTester(a.View, speedTestWidth, speedTestHeight)}
	a.panes.openInspection(inspectionTarget{card: cardSpeed})
	r.reads("198.1", "1.69")
	ended, ok := events[split].(core.ReplyEnded)
	if !ok {
		t.Fatalf("Event %d is a %T, want the end of a reply", split, events[split])
	}
	cv.state().Apply(ended)
	cv.replyOutput = replyOutput{ended.RunID, ended.Turn, ended.Message.Usage.OutputTokens}
	cv.live.Notify()
	r.reads("162.7", "1.92")
	if !r.shows("67") {
		t.Errorf("the replies are %q", r.tt.Texts())
	}
}

// One reply alone shows as a dot on both axes.
func TestSpeedOfOneReply(t *testing.T) {
	r := speedRig(t, speedRecord[:1], speedTestWidth, speedTestHeight)
	r.reads("122.0", "1.56")
	r.click("By time")
	r.reads("122.0", "1.56")
	for axis := range 2 {
		plot := newSpeedPlot(speedSeriesOf(r.app.usage.replies.Peek()).within(speedWindow{}), axis)
		if !plot.curve[speedRate].alone(0) {
			t.Errorf("axis %d draws no dot", axis)
		}
	}
}

// In a conversation of a thousand replies the cursor makes no element and
// shapes no curve anew.
func TestSpeedCursorOverAThousandReplies(t *testing.T) {
	made := func(replies int) (*cardRig, int) {
		a, _ := usageAppWith(t, speedEvents(manyReplies(replies)))
		r := &cardRig{t, a, ui.NewTester(a.View, speedTestWidth, speedTestHeight)}
		settle(r.tt)
		before := r.tt.Stats().Made
		a.panes.openInspection(inspectionTarget{card: cardSpeed})
		settle(r.tt)
		return r, r.tt.Stats().Made - before
	}
	_, few := made(10)
	r, many := made(1000)
	if many > few {
		t.Errorf("the view makes %d elements for a thousand replies and %d for ten", many, few)
	}
	r.tt.MoveTo(r.sample(speedRate, 400))
	settle(r.tt)
	before, remakes := r.tt.Stats(), len(r.tt.Remakes())
	const moves = 20
	for i := range moves {
		r.tt.MoveTo(r.sample(speedRate, 403+3*i))
	}
	after := r.tt.Stats()
	if after.Made != before.Made || len(r.tt.Remakes()) != remakes {
		t.Errorf("%d moves made %d elements in %d rebuilds", moves, after.Made-before.Made, len(r.tt.Remakes())-remakes)
	}
	// A move paints the two cursors, the two headings and what holds them.
	if painted := (after.Painted - before.Painted) / moves; painted > 40 {
		t.Errorf("a move paints %d elements", painted)
	}
}

// Nothing is cut at any width: every part of the view stands inside the pane,
// and the page scrolls when the window is low.
func TestSpeedFitsTheWindow(t *testing.T) {
	r := recordRig(t)
	for _, width := range []float32{480, 560, 700, 860, 1000, 1480} {
		for _, height := range []float32{420, 900} {
			r.tt.Resize(width, height)
			settle(r.tt)
			var last ui.Rect
			for _, name := range []string{"By reply", "Time window: All replies", "Output speed chart", "First token chart", "Median Output speed", "Compaction gaps", "Total output"} {
				last = r.mustFind(name)
				if last.X < 0 || last.X+last.W > width {
					t.Errorf("%s at %vx%v stands at %v", name, width, height, last)
				}
			}
			value, median := r.mustFind("Output speed 162.7"), r.mustFind("Average Output speed")
			if value.Y+value.H > median.Y && value.X+value.W > median.X {
				t.Errorf("at %v the reading %v runs into the average %v", width, value, median)
			}
			if chart := r.mustFind("First token chart"); chart.H < delayLeast || chart.Y+chart.H > last.Y {
				t.Errorf("at %vx%v the chart is %v over the figures at %v", width, height, chart, last)
			}
		}
	}
}

// The notes come into view also when the page is scrolled down.
func TestSpeedNotesScrollIntoView(t *testing.T) {
	r := speedRig(t, speedRecord, speedTestWidth, 420)
	r.tt.Scroll(ui.Point{X: 800, Y: 250}, 0, 2000)
	settle(r.tt)
	r.click("How it’s measured")
	if box := r.mustFind(speedNotes[0]); box.Y < contextHeaderHeight || box.Y+box.H > 420 {
		t.Errorf("the notes stand at %v", box)
	}
}
