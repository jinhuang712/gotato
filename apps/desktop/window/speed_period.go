package window

import (
	"time"

	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
)

// periodWay is the width of one choice of the time window, in points.
const periodWay = 42

// periodButton builds the button that names the time window and opens its panel.
func (v *speedView) periodButton(timed func() bool) {
	name := func() string { return v.window.Get().label(v.now.zone()) }
	button := ui.ButtonBase().Key("speed-period").Label(func() string { return "Time window: " + name() }).Expanded(v.period.Get).Disabled(func() bool { return !timed() }).
		OnClick(func() {
			v.period.Set(!v.period.Peek())
			v.gaps.Set(false)
		})
	v.trendChoice(button, name, v.period)
}

// periodPanel builds the panel of the time window: its dates and clock times,
// the choices, and the track of the whole session.
func (v *speedView) periodPanel() {
	dates := func() string { return datesText(v.shown.Get().in(v.now.zone())) }
	clocks := func() string { return v.shown.Get().clocks(v.now.zone()) }
	v.block().Key("speed-period-panel").Style(s.NoShrink(true), s.Padding(trendNotePad), s.Margin(-gapLoose, 0, contextPad-gapTight, 0)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.Gap(gapLoose), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Gap(gapLoose), s.NoShrink(true)).Children(func() {
				v.figuresOf(dates, v.look.text).Style(s.FontWeight(weightBold))
				v.figuresOf(clocks, v.look.text2)
			})
			v.presets()
		})
		v.track()
		session := func(end func(timeRange) time.Time) func() string {
			return func() string { return end(v.series.Get().session()).In(v.now.zone()).Format(clockLayout) }
		}
		ui.Row().Style(s.Justify(s.SpaceBetween)).Children(func() {
			v.figuresOf(session(func(r timeRange) time.Time { return r.from }), v.look.text2)
			v.figuresOf(session(func(r timeRange) time.Time { return r.to }), v.look.text2)
		})
	})
}

// presets builds the choices of the time window. One taken closes the panel,
// and none is chosen while the range is the person's own.
func (v *speedView) presets() {
	at := func() int {
		for i, preset := range speedPresets {
			if preset.window == v.window.Get() {
				return i
			}
		}
		return -1
	}
	chosen := ui.NewSignal(ui.Untrack(at))
	seg := v.segmentFrame(chosen)
	seg.Group.Label("Time window").KeepFocus().Style(s.Width(float32(len(speedPresets)*periodWay)), s.NoShrink(true)).Children(func() {
		for i, preset := range speedPresets {
			v.segment(seg.Segment().Label(preset.name), "speed-period", preset.name, func() bool { return chosen.Get() == i })
		}
	})
	ui.Watch(at, func(i, _ int) { chosen.Set(i) })
	ui.Watch(chosen.Get, func(i, _ int) {
		if i >= 0 && speedPresets[i].window != v.window.Peek() {
			v.window.Set(speedPresets[i].window)
			v.period.Set(false)
		}
	})
}
