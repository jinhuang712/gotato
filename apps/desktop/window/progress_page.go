package window

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The measures of the expanded progress, in points.
const (
	// progressBar is the height of the bar, progressBarGap the room between
	// two of its segments, and progressSegment the least width of one.
	progressBar     = 5
	progressBarGap  = 4
	progressSegment = 6
	// progressBarOver, progressNowOver and progressSectionOver are the room
	// over the bar, the step under way and each list of steps.
	progressBarOver     = 16
	progressNowOver     = 29
	progressSectionOver = 30
	// progressHeading is the size of the step under way, progressStepPad the
	// room over and under a step of a list, and progressStepGap the room
	// between its mark and its label.
	progressHeading = 22
	progressStepPad = 9
	progressStepGap = 12
)

// planPage builds the present plan: how it stands, the step under way, the steps
// to come and those done. Each step stands once, with its whole text.
func (v *progressView) planPage(report *ui.Memo[plan]) ui.Element {
	unfolded := ui.NewSignal(true)
	return ui.Column().Style(s.NoShrink(true)).Children(func() {
		ui.Show(func() bool { return len(report.Get().steps) > 0 }, func() {
			v.planHead(report)
			v.planBar(report)
			v.planNow(report)
			v.planBlockedSteps(report)
			v.planNext(report)
			v.planCompleted(report, unfolded)
		}, func() { v.a.label("No active plan") })
	})
}

// planLook is the mark, the color and the word of a state of the plan.
func (v *progressView) planLook(state planState) (*ui.SVG, s.Color, string) {
	switch state {
	case planRunning:
		return iconNow, v.a.look.running, "In progress"
	case planBlocked:
		return iconAlert, v.a.look.warn, "Blocked"
	case planStopped:
		return iconHalted, v.a.look.text2, "Stopped"
	case planDone:
		return iconDone, v.a.look.ok, "Completed"
	default:
		return iconTodo, v.a.look.text2, "Pending"
	}
}

// planHead builds the first line: how the plan stands, and how many of its
// steps are done.
func (v *progressView) planHead(report *ui.Memo[plan]) {
	a := v.a
	ui.Row().Style(s.Gap(gapLoose)).Children(func() {
		ui.DynamicOn(func() planState { return report.Get().state }, func(state planState) {
			mark, ink, word := v.planLook(state)
			a.mark(mark, ink, contextMarkSize)
			ui.Text(word).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium), s.TextColor(ink), s.SingleLine(true))
		})
		ui.Spacer()
		ui.Row().Style(s.Gap(gapTight-2), s.FontSize(sizeUI), s.FontFeatures("tnum"), s.NoShrink(true)).Children(func() {
			ui.Text(func() string {
				p := report.Get()
				return fmt.Sprintf("%d of %d", p.done, len(p.steps))
			}).Style(s.FontWeight(weightBold), s.SingleLine(true))
			ui.Text("completed").Style(s.TextColor(a.look.text2), s.SingleLine(true))
		})
	})
}

// segmented reports whether a bar of this width has room for one segment a
// step. A width not yet laid out has.
func segmented(width float32, steps int) bool {
	return width == 0 || width >= float32(steps*(progressSegment+progressBarGap)-progressBarGap)
}

// planSegments is what a bar draws: a letter a step, "1" for a done one, which
// is drawn in ink.
type planSegments struct {
	steps string
	ink   s.Color
	whole bool
}

// segmentsOf is the bar of steps in a width.
func segmentsOf(steps []timeline.Step, ink s.Color, width float32) planSegments {
	var letters strings.Builder
	for _, st := range steps {
		if st.State == timeline.StepDone {
			letters.WriteByte('1')
		} else {
			letters.WriteByte('0')
		}
	}
	return planSegments{letters.String(), ink, !segmented(width, len(steps))}
}

// planBar builds the bar of the steps done: a segment a step, or one plain bar
// when the steps are too many for that.
func (v *progressView) planBar(report *ui.Memo[plan]) {
	a := v.a
	bar := ui.Row().Label("Steps completed").Style(s.Height(progressBar), s.NoShrink(true), s.Margin(progressBarOver, 0, 0, 0))
	size := bar.Size()
	bar.Children(func() {
		ui.DynamicOn(func() planSegments {
			ink := a.look.running
			switch report.Get().state {
			case planDone:
				ink = a.look.ok
			case planStopped:
				ink = a.look.muted
			}
			return segmentsOf(a.convs.semantic().Steps, ink, size.Get().Width)
		}, v.segments)
	})
}

func (v *progressView) segments(bar planSegments) {
	piece := func(share int, ink s.Color) ui.Element {
		return ui.Box().Style(s.Height(s.Fill), s.Basis(0), s.Grow(float32(share)), s.Background(ink))
	}
	if bar.whole {
		done := strings.Count(bar.steps, "1")
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(partsRound), s.Overflow(s.Clip)).Children(func() {
			piece(done, bar.ink)
			piece(len(bar.steps)-done, v.a.look.fill2)
		})
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(progressBarGap)).Children(func() {
		for _, step := range bar.steps {
			ink := v.a.look.fill2
			if step == '1' {
				ink = bar.ink
			}
			piece(1, ink).Style(s.Radius(partsRound))
		}
	})
}

// planNow builds the step under way, large, and under it what the Agent says
// it is doing. Neither keeps room when there is nothing to say.
func (v *progressView) planNow(report *ui.Memo[plan]) {
	heading := func() string { return report.Get().heading() }
	status := func() string { return report.Get().status }
	ui.Show(func() bool { return heading() != "" || status() != "" }, func() {
		ui.Column().Style(s.Margin(progressNowOver, 0, 0, 0), s.Gap(gapLoose)).Children(func() {
			ui.Show(func() bool { return heading() != "" }, func() {
				ui.Text(heading).Style(s.FontSize(progressHeading), s.FontWeight(weightBold), s.LineHeight(stepLine))
			})
			ui.Show(func() bool { return status() != "" }, func() {
				ui.Text(status).Style(s.FontSize(contextHeadingSize), s.LineHeight(stepLine), s.TextColor(v.a.look.text2))
			})
		})
	})
}

// planRows builds steps one under the other, each with a mark.
func (v *progressView) planRows(steps func() []numberedStep, mark *ui.SVG, markInk, ink s.Color) {
	ui.For(steps, func(n numberedStep) numberedStep { return n }, func(n numberedStep) {
		ui.Row().Style(s.Gap(progressStepGap), s.NoShrink(true), s.Padding(progressStepPad, 0)).Children(func() {
			ui.Icon(mark).Style(s.Width(contextMarkSize), s.Height(sizeBody*stepLine), s.NoShrink(true), s.AlignSelf(s.Start), s.TextColor(markInk))
			ui.Text(n.step.Label).Style(s.FontSize(sizeBody), s.LineHeight(stepLine), s.TextColor(ink), s.Grow(1), s.MinWidth(0))
		})
	})
}

// planBlockedSteps builds the blocked steps the heading does not show.
func (v *progressView) planBlockedSteps(report *ui.Memo[plan]) {
	steps := func() []numberedStep { return report.Get().blocked() }
	ui.Show(func() bool { return len(steps()) > 0 }, func() {
		ui.Column().Style(s.Margin(progressSectionOver, 0, 0, 0)).Children(func() {
			ui.Show(func() bool { return report.Get().state != planBlocked }, func() { contextHead("Blocked", nil) })
			v.planRows(steps, iconAlert, v.a.look.warn, v.a.look.text)
		})
	})
}

// planNext builds the steps still to come.
func (v *progressView) planNext(report *ui.Memo[plan]) {
	steps := func() []numberedStep { return report.Get().next() }
	ui.Show(func() bool { return len(steps()) > 0 }, func() {
		ui.Column().Style(s.Margin(progressSectionOver, 0, 0, 0)).Children(func() {
			contextHead("Up next", nil)
			v.planRows(steps, iconTodo, v.a.look.muted, v.a.look.text)
		})
	})
}

// planCompleted builds the steps that are done under a heading that folds
// them. Once the plan is finished they are what there is to see, and stay.
func (v *progressView) planCompleted(report *ui.Memo[plan], unfolded *ui.Signal[bool]) {
	a := v.a
	steps := func() []numberedStep { return report.Get().completed() }
	ui.Show(func() bool { return len(steps()) > 0 }, func() {
		ui.Column().Style(s.Margin(progressSectionOver, 0, 0, 0)).Children(func() {
			ui.DynamicOn(func() bool { return report.Get().state == planDone }, func(finished bool) {
				if finished {
					contextHead("Completed", nil)
					v.planRows(steps, iconDone, a.look.ok, a.look.text2)
					return
				}
				v.completedToggle(func() int { return len(steps()) }, unfolded)
				ui.Show(unfolded.Get, func() { v.planRows(steps, iconDone, a.look.muted, a.look.text2) })
			})
		})
	})
}

// completedToggle builds the heading that folds the done steps.
func (v *progressView) completedToggle(count func() int, unfolded *ui.Signal[bool]) {
	a := v.a
	row := a.messageToggle("progress-completed", "Completed steps", unfolded)
	row.Style(s.Height(controlHeight), s.AlignSelf(s.Start), s.Padding(0, contextInset), s.Margin(0, -contextInset)).Children(func() {
		ui.Text("Completed").Style(s.FontSize(contextHeadingSize), s.TextColor(a.look.text2), s.SingleLine(true))
		ui.Text(func() string { return fmt.Sprint(count()) }).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true), s.FontFeatures("tnum"))
		a.messageChevron(unfolded)
	})
}
