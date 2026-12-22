package window

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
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

// planState is how the plan the Agent reported stands.
type planState int

const (
	planPending planState = iota
	planRunning
	planBlocked
	planStopped
	planDone
)

// plan is what the expanded progress shows of the Agent's last report. now is
// the place of the step under way, or else of the first blocked one, or -1.
type plan struct {
	steps  []numberedStep
	status string
	state  planState
	done   int
	now    int
}

// plan reads the plan of the open conversation.
func (a *App) plan() plan {
	sem := a.semantic()
	p := plan{steps: a.numberedSteps(), status: sem.Status, done: sem.Done(), now: stepAt(sem.Steps, timeline.StepInProgress)}
	if p.now < 0 {
		p.now = stepAt(sem.Steps, timeline.StepBlocked)
	}
	p.state = planStateOf(p, a.runStopped())
	if p.state == planDone {
		p.now = -1
	}
	return p
}

// stepAt is the place of the first step in a state, or -1.
func stepAt(steps []timeline.Step, state timeline.StepState) int {
	return slices.IndexFunc(steps, func(st timeline.Step) bool { return st.State == state })
}

// planStateOf is how a plan stands: a finished one stays so, and any other is
// the last report of a Run the person stopped, or what its step now says.
func planStateOf(p plan, stopped bool) planState {
	switch {
	case len(p.steps) > 0 && p.done == len(p.steps):
		return planDone
	case stopped:
		return planStopped
	case p.now < 0:
		return planPending
	case p.steps[p.now].step.State == timeline.StepBlocked:
		return planBlocked
	default:
		return planRunning
	}
}

// runStopped reports whether the person stopped the last Run of the open
// conversation, as it stands on screen.
func (a *App) runStopped() bool {
	cv := a.conv()
	return cv != nil && !cv.elsewhere() && cv.state().Run().Status == core.RunStatusCanceled
}

func samePlan(x, y plan) bool {
	return x.state == y.state && x.now == y.now && x.status == y.status && slices.Equal(x.steps, y.steps)
}

// heading is what stands large over the lists: the step under way, or that all
// are done.
func (p plan) heading() string {
	switch {
	case p.state == planDone:
		return "All steps complete"
	case p.now >= 0:
		return p.steps[p.now].step.Label
	default:
		return ""
	}
}

// where is the steps of the plan that keep holds for.
func (p plan) where(keep func(numberedStep) bool) []numberedStep {
	return slices.DeleteFunc(slices.Clone(p.steps), func(n numberedStep) bool { return !keep(n) })
}

// blocked is the blocked steps that are not the heading.
func (p plan) blocked() []numberedStep {
	return p.where(func(n numberedStep) bool { return n.step.State == timeline.StepBlocked && n.at != p.now })
}

// next is the steps still to come.
func (p plan) next() []numberedStep {
	return p.where(func(n numberedStep) bool {
		return n.step.State != timeline.StepDone && n.step.State != timeline.StepBlocked && n.at != p.now
	})
}

// completed is the steps that are done.
func (p plan) completed() []numberedStep {
	return p.where(func(n numberedStep) bool { return n.step.State == timeline.StepDone })
}

// planPage builds the present plan: how it stands, the step under way, the steps
// to come and those done. Each step stands once, with its whole text.
func (a *App) planPage(report *ui.Memo[plan]) ui.Element {
	unfolded := ui.NewSignal(true)
	return ui.Column().Style(s.NoShrink(true)).Children(func() {
		ui.Show(func() bool { return len(report.Get().steps) > 0 }, func() {
			a.planHead(report)
			a.planBar(report)
			a.planNow(report)
			a.planBlockedSteps(report)
			a.planNext(report)
			a.planCompleted(report, unfolded)
		}, func() { a.label("No active plan") })
	})
}

// planLook is the mark, the color and the word of a state of the plan.
func (a *App) planLook(state planState) (*ui.SVG, s.Color, string) {
	switch state {
	case planRunning:
		return iconNow, a.look.running, "In progress"
	case planBlocked:
		return iconAlert, a.look.warn, "Blocked"
	case planStopped:
		return iconNow, a.look.text2, "Last reported"
	case planDone:
		return iconDone, a.look.ok, "Completed"
	default:
		return iconTodo, a.look.text2, "Pending"
	}
}

// planHead builds the first line: how the plan stands, and how many of its
// steps are done. A stopped Run is said over it.
func (a *App) planHead(report *ui.Memo[plan]) {
	ui.Show(func() bool { return report.Get().state == planStopped }, func() {
		ui.Row().Style(s.Gap(gapLoose), s.Margin(0, 0, contextGap/2, 0)).Children(func() {
			a.mark(iconStop, a.look.muted, contextMarkSize)
			a.label("Run stopped").Style(s.TextColor(a.look.text2))
		})
	})
	ui.Row().Style(s.Gap(gapLoose)).Children(func() {
		ui.DynamicOn(func() planState { return report.Get().state }, func(state planState) {
			mark, ink, word := a.planLook(state)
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
func (a *App) planBar(report *ui.Memo[plan]) {
	bar := ui.Row().Label("Steps completed").Style(s.Height(progressBar), s.NoShrink(true), s.Margin(progressBarOver, 0, 0, 0))
	size := bar.Size()
	bar.Children(func() {
		ui.DynamicOn(func() planSegments {
			ink := a.look.running
			if report.Get().state == planDone {
				ink = a.look.ok
			}
			return segmentsOf(a.semantic().Steps, ink, size.Get().Width)
		}, a.segments)
	})
}

func (a *App) segments(bar planSegments) {
	piece := func(share int, ink s.Color) ui.Element {
		return ui.Box().Style(s.Height(s.Fill), s.Basis(0), s.Grow(float32(share)), s.Background(ink))
	}
	if bar.whole {
		done := strings.Count(bar.steps, "1")
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(partsRound), s.Overflow(s.Clip)).Children(func() {
			piece(done, bar.ink)
			piece(len(bar.steps)-done, a.look.fill2)
		})
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(progressBarGap)).Children(func() {
		for _, step := range bar.steps {
			ink := a.look.fill2
			if step == '1' {
				ink = bar.ink
			}
			piece(1, ink).Style(s.Radius(partsRound))
		}
	})
}

// planNow builds the step under way, large, and under it what the Agent says
// it is doing. Neither keeps room when there is nothing to say.
func (a *App) planNow(report *ui.Memo[plan]) {
	heading := func() string { return report.Get().heading() }
	status := func() string { return report.Get().status }
	ui.Show(func() bool { return heading() != "" || status() != "" }, func() {
		ui.Column().Style(s.Margin(progressNowOver, 0, 0, 0), s.Gap(gapLoose)).Children(func() {
			ui.Show(func() bool { return heading() != "" }, func() {
				ui.Text(heading).Style(s.FontSize(progressHeading), s.FontWeight(weightBold), s.LineHeight(stepLine))
			})
			ui.Show(func() bool { return status() != "" }, func() {
				ui.Text(status).Style(s.FontSize(contextHeadingSize), s.LineHeight(stepLine), s.TextColor(a.look.text2))
			})
		})
	})
}

// planRows builds steps one under the other, each with a mark.
func (a *App) planRows(steps func() []numberedStep, mark *ui.SVG, markInk, ink s.Color) {
	ui.For(steps, func(n numberedStep) numberedStep { return n }, func(n numberedStep) {
		ui.Row().Style(s.Gap(progressStepGap), s.NoShrink(true), s.Padding(progressStepPad, 0)).Children(func() {
			ui.Icon(mark).Style(s.Width(contextMarkSize), s.Height(sizeBody*stepLine), s.NoShrink(true), s.AlignSelf(s.Start), s.TextColor(markInk))
			ui.Text(n.step.Label).Style(s.FontSize(sizeBody), s.LineHeight(stepLine), s.TextColor(ink), s.Grow(1), s.MinWidth(0))
		})
	})
}

// planBlockedSteps builds the blocked steps the heading does not show.
func (a *App) planBlockedSteps(report *ui.Memo[plan]) {
	steps := func() []numberedStep { return report.Get().blocked() }
	ui.Show(func() bool { return len(steps()) > 0 }, func() {
		ui.Column().Style(s.Margin(progressSectionOver, 0, 0, 0)).Children(func() {
			a.planRows(steps, iconAlert, a.look.warn, a.look.text)
		})
	})
}

// planNext builds the steps still to come.
func (a *App) planNext(report *ui.Memo[plan]) {
	steps := func() []numberedStep { return report.Get().next() }
	ui.Show(func() bool { return len(steps()) > 0 }, func() {
		ui.Column().Style(s.Margin(progressSectionOver, 0, 0, 0)).Children(func() {
			contextHead("Up next", nil)
			a.planRows(steps, iconTodo, a.look.muted, a.look.text)
		})
	})
}

// planCompleted builds the steps that are done under a heading that folds
// them. Once the plan is finished they are what there is to see, and stay.
func (a *App) planCompleted(report *ui.Memo[plan], unfolded *ui.Signal[bool]) {
	steps := func() []numberedStep { return report.Get().completed() }
	ui.Show(func() bool { return len(steps()) > 0 }, func() {
		ui.Column().Style(s.Margin(progressSectionOver, 0, 0, 0)).Children(func() {
			ui.DynamicOn(func() bool { return report.Get().state == planDone }, func(finished bool) {
				if finished {
					contextHead("Completed", nil)
					a.planRows(steps, iconDone, a.look.ok, a.look.text2)
					return
				}
				a.completedToggle(func() int { return len(steps()) }, unfolded)
				ui.Show(unfolded.Get, func() { a.planRows(steps, iconDone, a.look.muted, a.look.text2) })
			})
		})
	})
}

// completedToggle builds the heading that folds the done steps.
func (a *App) completedToggle(count func() int, unfolded *ui.Signal[bool]) {
	row := a.messageToggle("progress-completed", "Completed steps", unfolded)
	row.Style(s.Height(controlHeight), s.AlignSelf(s.Start), s.Padding(0, contextInset), s.Margin(0, -contextInset)).Children(func() {
		ui.Text("Completed").Style(s.FontSize(contextHeadingSize), s.TextColor(a.look.text2), s.SingleLine(true))
		ui.Text(func() string { return fmt.Sprint(count()) }).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true), s.FontFeatures("tnum"))
		a.messageChevron(unfolded)
	})
}
