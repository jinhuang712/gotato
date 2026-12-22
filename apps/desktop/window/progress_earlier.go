package window

import (
	"fmt"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The measures of the earlier plans, in points.
const (
	// earlierShown is how many of them stand under the present plan.
	earlierShown = 3
	// earlierRow and historyRow are the height of a plan there and in the
	// history, and historyHead that of the name of a day, which has historyOver
	// over it.
	earlierRow  = 42
	historyRow  = 48
	historyHead = 36
	historyOver = 18
	// earlierBar and earlierBarTall are the size of its bar, and the others the
	// width of its columns.
	earlierBar     = 96
	earlierBarTall = 4
	earlierCount   = 48
	earlierTime    = 66
	historyTime    = 48
	historyState   = 72
	// earlierWide is the least width with room for the bar and the state.
	earlierWide = 480
	// recordStep is the room over and under a step of an open plan.
	recordStep = 8
	// historyWay is the width of a choice between the plan and the history.
	historyWay = 98
)

// iconHalted is a plan that was left before its end.
var iconHalted = icon(`<circle cx="8" cy="8" r="5.6"/><rect x="6" y="6" width="4" height="4" rx=".8"/>`)

// earlierState is how an earlier plan was left.
func earlierState(steps []timeline.Step) planState {
	switch {
	case !slices.ContainsFunc(steps, func(st timeline.Step) bool { return st.State != timeline.StepDone }):
		return planDone
	case stepAt(steps, timeline.StepBlocked) >= 0:
		return planBlocked
	default:
		return planStopped
	}
}

// earlierLook is the mark, the color and the word of how a plan was left.
func (a *App) earlierLook(p timeline.Plan) (*ui.SVG, s.Color, string) {
	state := earlierState(p.Steps)
	if state == planStopped {
		return iconHalted, a.look.text2, "Stopped"
	}
	return a.planLook(state)
}

// dayText names the day of a time as seen from now: Today, Yesterday, or its
// date, with the year when it is another.
func dayText(at, now time.Time) string {
	at = at.In(now.Location())
	switch ago := daysAgo(at, now); {
	case ago <= 0:
		return dayNames[0]
	case ago == 1:
		return dayNames[1]
	case at.Year() != now.Year():
		return at.Format(dayLayout + " 2006")
	}
	return at.Format(dayLayout)
}

func hourText(at, now time.Time) string { return at.In(now.Location()).Format("15:04") }

// planList is how a part of the view shows plans: which is open, whether the
// rows have room for the bar, and whether the part is the history.
type planList struct {
	open    *ui.Signal[uint64]
	wide    *ui.Memo[bool]
	history bool
}

func (v *progressView) list(part int, width func() float32) planList {
	return planList{
		open: v.open[part], history: part == progressHistory,
		wide: ui.NewMemo(func() bool { return width() == 0 || width() >= earlierWide }),
	}
}

// shown are the plans that stand under the present one: the newest, and the open
// one when others came since it was opened.
func (v *progressView) shown() []timeline.Plan {
	plans, open := v.plans.Get(), v.open[progressCurrent].Get()
	if len(plans) <= earlierShown {
		return plans
	}
	out := slices.Clone(plans[:earlierShown])
	if at := slices.IndexFunc(plans, func(p timeline.Plan) bool { return p.Number == open }); at >= earlierShown {
		out = append(out, plans[at])
	}
	return out
}

// earlier builds the newest of the earlier plans, and the way to all of them.
func (v *progressView) earlier(list planList) {
	a := v.a
	ui.Column().Style(s.NoShrink(true), s.Margin(progressSectionOver, 0, 0, 0)).Children(func() {
		ui.Row().Style(s.Height(controlHeight), s.Margin(0, 0, gapTight, 0), s.Gap(gapLoose)).Children(func() {
			a.mark(contextClock, a.look.text2, contextMarkSize)
			contextHeading("Earlier plans")
			a.figuresOf(func() string { return fmt.Sprint(len(v.plans.Get())) }, a.look.muted)
			ui.Spacer()
			ui.Show(func() bool { return len(v.plans.Get()) > earlierShown }, func() {
				a.textButton("progress-history", "Show all", nil, iconRight).Style(s.Margin(0, -padControl, 0, 0), s.FontSize(sizeCaption)).
					OnClick(func() { v.part.Set(progressHistory) })
			})
		})
		v.plansOf(v.shown, list)
	})
}

// plansOf builds plans one under the other.
func (v *progressView) plansOf(plans func() []timeline.Plan, list planList) {
	type standing struct {
		number uint64
		at     time.Time
	}
	ui.For(plans, func(p timeline.Plan) standing { return standing{p.Number, p.At} }, func(p timeline.Plan) { v.plan(p, list) })
}

// plan builds the row of an earlier plan, which opens in place.
func (v *progressView) plan(p timeline.Plan, list planList) {
	a := v.a
	open := ui.NewMemo(func() bool { return list.open.Get() == p.Number })
	row := ui.ButtonBase().Label(p.Name).Expanded(open).
		Style(s.Radius(radiusControl), s.Justify(s.Start), s.Gap(progressStepGap), s.NoShrink(true), s.Padding(0, contextInset), s.Margin(0, -contextInset), ground, s.When(open, s.Background(a.look.fill))).
		OnClick(func() {
			if open.Peek() {
				list.open.Set(0)
				return
			}
			list.open.Set(p.Number)
		})
	line := v.earlierLine
	if list.history {
		line = v.historyLine
	}
	row.Children(func() {
		line(row, p, list)
		ui.Show(open.Get, func() { a.mark(iconDown, a.look.muted, trendFigureIcon) }, func() { a.mark(iconRight, a.look.muted, trendFigureIcon) })
	})
	ui.Show(open.Get, func() { v.record(p, list) })
}

func (v *progressView) earlierLine(row ui.Element, p timeline.Plan, list planList) {
	a := v.a
	row.Style(s.Height(earlierRow))
	mark, ink, _ := a.earlierLook(p)
	a.mark(mark, ink, contextMarkSize)
	planName(p)
	ui.Show(list.wide.Get, func() { a.earlierBar(p, ink) })
	a.cell(doneCount(p), earlierCount, a.look.text2).Style(s.FontSize(sizeCaption))
	ui.Text(func() string {
		if now := v.now.Get(); daysAgo(p.At, now) > 0 {
			return dayText(p.At, now)
		}
		return hourText(p.At, v.now.Get())
	}).Style(s.Width(earlierTime), s.NoShrink(true), s.TextAlign(s.End), s.FontSize(sizeCaption), s.FontFeatures("tnum"), s.TextColor(a.look.text2), s.SingleLine(true))
}

func (v *progressView) historyLine(row ui.Element, p timeline.Plan, list planList) {
	a := v.a
	row.Style(s.Height(historyRow))
	mark, ink, word := a.earlierLook(p)
	a.figures(hourText(p.At, v.now.Peek()), a.look.text2).Style(s.Width(historyTime))
	a.mark(mark, ink, contextMarkSize)
	planName(p)
	ui.Show(list.wide.Get, func() {
		a.figures(word, ink).Style(s.Width(historyState))
		a.earlierBar(p, ink)
	})
	a.cell(doneCount(p), earlierCount, a.look.text2).Style(s.FontSize(sizeCaption))
}

func planName(p timeline.Plan) {
	ui.Text(p.Name).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium), s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0)).Tooltip(p.Name)
}

func doneCount(p timeline.Plan) string { return fmt.Sprintf("%d / %d", p.Done(), len(p.Steps)) }

func (a *App) earlierBar(p timeline.Plan, ink s.Color) {
	ui.Row().Style(s.Width(earlierBar), s.Height(earlierBarTall), s.NoShrink(true)).Children(func() {
		a.segments(segmentsOf(p.Steps, ink, earlierBar))
	})
}

// record builds what an earlier plan opens to: how it was left and when, its
// last status, and its steps as they were last reported.
func (v *progressView) record(p timeline.Plan, list planList) {
	a := v.a
	left := float32(contextMarkSize + progressStepGap)
	if list.history {
		left += historyTime + progressStepGap
	}
	ui.Column().Style(s.NoShrink(true), s.Padding(gapTight, 0, progressStepGap, left), s.Gap(gapLoose)).Children(func() {
		// A wide row of the history says it already, under the name of the day.
		ui.Show(func() bool { return !list.history || !list.wide.Get() }, func() { v.recordState(p) })
		if p.Status != "" {
			ui.Text(p.Status).Style(s.FontSize(sizeUI), s.LineHeight(stepLine), s.TextColor(a.look.text2))
		}
		ui.Column().Children(func() {
			for i, st := range p.Steps {
				a.recordStep(i, st)
			}
		})
	})
}

func (v *progressView) recordState(p timeline.Plan) {
	a := v.a
	mark, ink, word := a.earlierLook(p)
	ui.Row().Style(s.Gap(gapLoose)).Children(func() {
		a.mark(mark, ink, iconSize)
		ui.Text(word).Style(s.FontSize(sizeCaption), s.FontWeight(weightMedium), s.TextColor(ink), s.SingleLine(true))
		a.figuresOf(func() string { return dayText(p.At, v.now.Get()) + " · " + hourText(p.At, v.now.Get()) }, a.look.text2)
	})
}

// recordStep builds one step of an earlier plan. Nothing works on it any more,
// so the one that was under way is gray.
func (a *App) recordStep(at int, st timeline.Step) {
	mark, markInk, ink := iconTodo, a.look.muted, a.look.text
	switch st.State {
	case timeline.StepDone:
		mark, ink = iconDone, a.look.text2
	case timeline.StepInProgress:
		mark, markInk = iconNow, a.look.text2
	case timeline.StepBlocked:
		mark, markInk = iconAlert, a.look.warn
	}
	ui.Row().Key(at).Style(s.Gap(progressStepGap), s.NoShrink(true), s.Padding(recordStep, 0)).Children(func() {
		ui.Icon(mark).Style(s.Width(iconSize), s.Height(sizeUI*stepLine), s.NoShrink(true), s.AlignSelf(s.Start), s.TextColor(markInk))
		ui.Text(st.Label).Style(s.FontSize(sizeUI), s.LineHeight(stepLine), s.TextColor(ink), s.Grow(1), s.MinWidth(0))
	})
}
