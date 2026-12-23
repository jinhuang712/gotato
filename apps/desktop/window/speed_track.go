package window

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	s "github.com/egoist/mygo/style"
)

// The sizes of the track of a session, in points.
const (
	trackTall   = 28
	trackEdge   = 7
	trackInset  = 3
	trackStroke = 1.5
	trackGrip   = 10
	trackReach  = 9
	trackRound  = 3.5
	trackNotch  = 4
	// trackRangeRound rounds the chosen range.
	trackRangeRound = 3
	// trackCurveIn is the room between the bed of the track and its curve, and
	// trackGripIn that between the track and a handle, over and under each.
	trackCurveIn = 1
	trackGripIn  = 2
	// trackStep is how far an arrow key moves or resizes the range.
	trackStep = 15 * time.Second
)

// How strong the ink of the track is: the curve outside the range, and the fill
// and the border of the range.
const (
	trackQuiet = 0.6
	trackWash  = 0.09
	trackRing  = 0.45
)

// track builds the small speed curve of the whole session, on which the person
// selects the range the charts show.
func (v *speedView) track() {
	whole := ui.NewMemo(func() *speedPlot { return newSpeedPlot(v.series.Get().within(speedWindow{}), axisTime) })
	box := ui.Box().Key("speed-track").Label("Time range").Value(func() string { return v.shown.Get().timeRange.clocks(v.now.zone()) }).
		Description("Drag to select a range. The arrow keys move it, Shift and the arrow keys resize it, and Home shows all replies.").
		Focusable().Style(s.Height(trackTall), s.Margin(trendRowGap, 0, gapTight, 0), s.Radius(radiusPick), s.Cursor(s.CursorCrosshair))
	box.Draw(func(p *ui.Painter, r ui.Rect) { v.paintTrack(p, trackArea(r), whole.Peek()) })
	ui.Effect(func() {
		whole.Get()
		v.shown.Get()
		box.Repaint()
	})
	var drag *rangeDrag
	box.OnPointer(func(e ui.PointerEvent) {
		drag = v.dragged(drag, e, trackArea(ui.Rect{W: box.LayoutBounds().W}))
	})
	box.OnKey(v.trackKey)
}

// trackArea is the part of the track that stands for the session, between the
// halves of the handles at its ends.
func trackArea(r ui.Rect) ui.Rect {
	return ui.Rect{X: r.X + trackEdge, Y: r.Y, W: max(r.W-2*trackEdge, 1), H: r.H}
}

func (v *speedView) dragged(drag *rangeDrag, e ui.PointerEvent, r ui.Rect) *rangeDrag {
	session := v.series.Peek().session()
	at := session.at(min(max((e.X-r.X)/r.W, 0), 1))
	switch {
	case e.Kind == ui.PointerPress && e.Button == 0 && e.Clicks > 1:
		v.window.Set(speedWindow{})
	case e.Kind == ui.PointerPress && e.Button == 0:
		held := v.shown.Peek().timeRange
		return &rangeDrag{part: trackPart(session, held, e, r), at: at, held: held, session: session}
	case e.Kind == ui.PointerMove && drag != nil:
		if to := drag.to(at); to != drag.held || v.window.Peek().dragged() {
			v.window.Set(speedWindow{custom: to})
		}
		return drag
	}
	return nil
}

// trackPart is what a press on the track holds: a handle, the range, or, on the
// rest of the track, over the whole session or with Shift, a new range.
func trackPart(session, held timeRange, e ui.PointerEvent, r ui.Rect) rangePart {
	scale := chart.NewTime(session.from, session.to)
	from, to := chart.X(r, scale.At(held.from)), chart.X(r, scale.At(held.to))
	switch {
	case e.X >= to-trackReach && e.X <= to+trackReach:
		return rangeEnd
	case e.X >= from-trackReach && e.X <= from+trackReach:
		return rangeStart
	case e.X > from && e.X < to && held != session && e.Mods&ui.Shift == 0:
		return rangeWhole
	}
	return rangeNew
}

// trackKey moves the range with the arrow keys, resizes it with Shift, and
// shows the whole session with Home.
func (v *speedView) trackKey(e ui.KeyEvent) bool {
	by := trackStep
	switch e.Key {
	case ui.KeyHome:
		v.window.Set(speedWindow{})
		return true
	case ui.KeyLeft:
		by = -by
	case ui.KeyRight:
	default:
		return false
	}
	held, session := v.shown.Peek().timeRange, v.series.Peek().session()
	next := held.moved(by, session)
	if e.Mods&ui.Shift != 0 {
		next = rangeDrag{part: rangeStart, held: held, session: session}.to(held.from.Add(by))
	}
	if next != held {
		v.window.Set(speedWindow{custom: next})
	}
	return true
}

func (v *speedView) paintTrack(p *ui.Painter, r ui.Rect, whole *speedPlot) {
	look, held := v.look, v.shown.Peek().timeRange
	bed := ui.Rect{X: r.X, Y: r.Y + trackInset, W: r.W, H: r.H - 2*trackInset}
	curve := ui.Rect{X: r.X, Y: r.Y + trackInset + trackCurveIn, W: r.W, H: r.H - 2*trackInset - 2*trackCurveIn}
	from, to := chart.X(r, whole.time(held.from)), chart.X(r, whole.time(held.to))
	p.Fill(bed, look.fill, radiusPick)
	line := whole.curve[speedRate]
	line.paint(p, curve, look.text2.Alpha(trackQuiet), trackStroke)
	chosen := ui.Rect{X: from, Y: bed.Y, W: to - from, H: bed.H}
	p.Fill(chosen, look.running.Alpha(trackWash), trackRangeRound)
	p.Clip(chosen, 0, func() { line.paint(p, curve, look.running, trackStroke) })
	p.Border(chosen, look.running.Alpha(trackRing), 1, trackRangeRound)
	v.paintGrip(p, r, from)
	v.paintGrip(p, r, to)
}

func (v *speedView) paintGrip(p *ui.Painter, r ui.Rect, x float32) {
	grip := ui.Rect{X: x - trackGrip/2, Y: r.Y + trackGripIn, W: trackGrip, H: r.H - 2*trackGripIn}
	p.Fill(grip, v.look.canvas, trackRound)
	p.Border(grip, v.look.running, 1, trackRound)
	middle := r.Y + r.H/2
	p.Line(x, middle-trackNotch, x, middle+trackNotch, cursorLine, v.look.running)
}
