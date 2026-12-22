package window

import (
	"fmt"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// dateOf is the calendar day of a time in a zone, which groups the history.
func dateOf(at time.Time, zone *time.Location) string { return at.In(zone).Format(time.DateOnly) }

// planDay is a day of the history, with the first of its plans that was found.
type planDay struct {
	date string
	at   time.Time
}

// planDays are the days of plans, in the order of the plans.
func planDays(plans []timeline.Plan, zone *time.Location) []planDay {
	var days []planDay
	for _, p := range plans {
		date := dateOf(p.At, zone)
		if !slices.ContainsFunc(days, func(d planDay) bool { return d.date == date }) {
			days = append(days, planDay{date, p.At})
		}
	}
	return days
}

// history builds all earlier plans by day, under the way back to the present one.
func (v *progressView) history(place *ui.ScrollState, width func() float32) {
	list := v.list(progressHistory, width)
	v.keepsPlace(place, list, func(at int) float32 {
		return float32(at)*historyRow + float32(len(planDays(v.plans.Get()[:at+1], v.a.zone())))*(historyHead+historyOver)
	})
	v.historyBar()
	days := func() []planDay { return planDays(v.plans.Get(), v.a.zone()) }
	ui.For(days, func(d planDay) string { return d.date }, func(d planDay) {
		ui.Row().Style(s.Height(historyHead), s.NoShrink(true), s.Margin(historyOver-gapLoose, 0, 0, 0)).Children(func() {
			ui.Text(func() string { return dayText(d.at, v.now.Get()) }).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium), s.TextColor(v.a.look.text2), s.SingleLine(true))
		})
		ui.Column().Style(s.NoShrink(true), s.Margin(-gapLoose, 0, 0, 0)).Children(func() {
			v.plansOf(func() []timeline.Plan {
				return slices.DeleteFunc(slices.Clone(v.plans.Get()), func(p timeline.Plan) bool { return dateOf(p.At, v.a.zone()) != d.date })
			}, list)
		})
	})
}

// historyBar builds the choice between the present plan and the history, and how
// the present one stands.
func (v *progressView) historyBar() {
	a := v.a
	ui.Row().Style(s.NoShrink(true), s.Gap(gapLoose)).Children(func() {
		seg := ui.SegmentedBase(v.part)
		seg.Group.Label("Plans").Style(s.Width(progressParts*historyWay), s.NoShrink(true), s.Padding(2), s.Radius(radiusPick+2), s.Background(a.look.fill)).Children(func() {
			a.segment(seg.Segment().Label("Current"), "progress", "Current", func() bool { return v.part.Get() == progressCurrent })
			a.segmentOf(seg.Segment().Label("History"), "progress", v.inHistory, func() {
				ui.Row().Style(s.Gap(gapTight)).Children(func() {
					ui.Icon(contextClock).Style(s.Width(iconSize-2), s.Height(iconSize-2))
					ui.Text("History").Style(s.SingleLine(true))
					a.figuresOf(func() string { return fmt.Sprint(len(v.plans.Get())) }, a.look.muted)
				})
			})
		})
		ui.Spacer()
		ui.Show(func() bool { return len(v.report.Get().steps) > 0 }, v.currentButton)
	})
}

// currentButton says how the present plan stands, and leads back to it.
func (v *progressView) currentButton() {
	a := v.a
	ui.ButtonBase().Key("progress-current").Label("Back to the current plan").
		Style(s.Height(controlHeight), s.Padding(0, contextInset), s.Margin(0, -contextInset, 0, 0), s.Radius(radiusControl), s.Gap(gapTight), s.NoShrink(true), ground).
		OnClick(func() { v.part.Set(progressCurrent) }).
		Children(func() {
			ui.DynamicOn(func() planState { return v.report.Get().state }, func(state planState) {
				mark, ink, word := a.planLook(state)
				a.mark(mark, ink, iconSize)
				a.figures(word, ink).Style(s.FontWeight(weightMedium))
			})
			a.figuresOf(func() string { return a.progressNow().count() }, a.look.text2)
			a.mark(iconRight, a.look.muted, trendFigureIcon)
		})
}
