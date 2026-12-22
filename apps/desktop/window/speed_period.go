package window

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
)

// periodWay is the width of one choice of the time window, in points.
const periodWay = 42

// periodButton builds the button that names the time window and opens its panel.
func (v *speedView) periodButton(timed func() bool) {
	a := v.a
	name := func() string { return v.window.Get().label(a.zone()) }
	ui.ButtonBase().Key("speed-period").Label(func() string { return "Time window: " + name() }).Expanded(v.period.Get).Disabled(func() bool { return !timed() }).
		Style(s.Height(controlHeight), s.NoShrink(true), s.Padding(0, padControl), s.Margin(0, -padControl, 0, 0), s.Radius(radiusControl), s.Gap(gapTight), ground).
		OnClick(func() {
			v.period.Set(!v.period.Peek())
			v.gaps.Set(false)
		}).
		Children(func() {
			a.mark(clockIcon, a.look.text2, iconSize)
			a.figuresOf(name, a.look.text2)
			a.openChevron(v.period)
		})
}

// periodPanel builds the panel of the time window: its dates and clock times,
// the choices, and the track of the whole session.
func (v *speedView) periodPanel() {
	a := v.a
	dates := func() string { return datesText(v.shown.Get().in(a.zone())) }
	clocks := func() string { return v.shown.Get().clocks(a.zone()) }
	a.block().Key("speed-period-panel").Style(s.NoShrink(true), s.Padding(speedNotePad), s.Margin(-gapLoose, 0, contextPad-gapTight, 0)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.Gap(gapLoose), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Gap(gapLoose), s.NoShrink(true)).Children(func() {
				a.figuresOf(dates, a.look.text).Style(s.FontWeight(weightBold))
				a.figuresOf(clocks, a.look.text2)
			})
			v.presets()
		})
		v.track()
		session := func(end func(timeRange) time.Time) func() string {
			return func() string { return end(v.series.Get().session()).In(a.zone()).Format(clockLayout) }
		}
		ui.Row().Style(s.Justify(s.SpaceBetween)).Children(func() {
			a.figuresOf(session(func(r timeRange) time.Time { return r.from }), a.look.text2)
			a.figuresOf(session(func(r timeRange) time.Time { return r.to }), a.look.text2)
		})
	})
}

// presets builds the choices of the time window. One taken closes the panel,
// and none is chosen while the range is the person's own.
func (v *speedView) presets() {
	at := func() int { return slices.Index(speedPresets, v.window.Get().minutes) }
	chosen := ui.NewSignal(ui.Untrack(at))
	seg := ui.SegmentedBase(chosen)
	seg.Group.Label("Time window").KeepFocus().Style(s.Width(float32(len(speedPresets)*periodWay)), s.NoShrink(true), s.Padding(2), s.Radius(radiusPick+2), s.Background(v.a.look.fill)).Children(func() {
		for i, name := range speedPresetNames {
			v.a.segment(seg.Segment().Label(name), "speed-period", name, func() bool { return chosen.Get() == i })
		}
	})
	ui.Watch(at, func(i, _ int) { chosen.Set(i) })
	ui.Watch(chosen.Get, func(i, _ int) {
		if i >= 0 && speedPresets[i] != v.window.Peek().minutes {
			v.window.Set(speedWindow{minutes: speedPresets[i]})
			v.period.Set(false)
		}
	})
}
