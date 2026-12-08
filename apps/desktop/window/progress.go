package window

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The measures of the progress, in points.
const (
	// stepRow is the height of one step, and stepsOver the room over the
	// first one in a card.
	stepRow   = 24
	stepsOver = 4
	// stepsShown is the most steps a card shows at once.
	stepsShown = 6
	// stepsTall is the tallest the steps get in the details before they
	// scroll, stepGap the room between two steps there, and stepLine the
	// height of a line of their text as a multiple of its size.
	stepsTall = 320
	stepGap   = 6
	stepLine  = 1.4
)

// semantic is what the Agent reported in the open conversation, and none
// in a new one. A binding that calls it follows the conversation's Events.
func (a *App) semantic() timeline.Semantic {
	if cv := a.conv(); cv != nil {
		return cv.shown().Semantic
	}
	return timeline.Semantic{}
}

// numberedStep is a step of the progress with its place among the steps,
// which keys its row.
type numberedStep struct {
	at   int
	step timeline.Step
}

// numberedSteps is the steps of the open conversation, each with its place.
func (a *App) numberedSteps() []numberedStep {
	steps := a.semantic().Steps
	out := make([]numberedStep, len(steps))
	for i, st := range steps {
		out[i] = numberedStep{i, st}
	}
	return out
}

// stepNow is the place of the step under way, or else of the first one that
// is not done, or of the last.
func stepNow(steps []timeline.Step) int {
	for i, st := range steps {
		if st.State == timeline.StepInProgress {
			return i
		}
	}
	for i, st := range steps {
		if st.State != timeline.StepDone {
			return i
		}
	}
	return max(0, len(steps)-1)
}

// progressNow is what a card of the progress says in one line: the step
// under way, the steps done, and how many there are.
type progressNow struct {
	step     timeline.Step
	done, of int
}

// progressNow reads the progress of the open conversation.
func (a *App) progressNow() progressNow { return progressOf(a.semantic()) }

// progressOf is the progress in what an Agent reported.
func progressOf(sem timeline.Semantic) progressNow {
	now := progressNow{done: sem.Done(), of: len(sem.Steps)}
	if now.of > 0 {
		now.step = sem.Steps[stepNow(sem.Steps)]
	}
	return now
}

// count is the steps done of all of them, "2 / 5".
func (n progressNow) count() string { return fmt.Sprintf("%d / %d", n.done, n.of) }

// progressCard is the card of the Agent's progress: how many steps are
// done, from the medium size on the step under way, and in the large one
// every step. A click opens the steps with their whole text.
func (a *App) progressCard(card CardPref) cardFace {
	return cardFace{
		label:   "Progress card",
		body:    func() { a.progressFace(card) },
		details: func(*ui.Signal[bool]) { a.stepsWhole() },
	}
}

// progressBody is the height of what a medium or large card of the progress
// shows under its title.
func (a *App) progressBody(c CardPref) float32 {
	steps := 1
	if c.Size == cardLarge {
		steps = min(len(a.semantic().Steps), stepsShown)
	}
	return stepsOver + float32(steps)*stepRow
}

// progressLine is the width of what the small card over the composer says.
func (a *App) progressLine() float32 {
	now := a.progressNow()
	return iconSize + gapLoose + textWidth(now.step.Label, sizeUI) + gapLoose + textWidth(now.count(), sizeCaption)
}

// progressFace builds what the card of the progress shows at its size. Over
// the composer the small one says the step under way in place of its name.
func (a *App) progressFace(card CardPref) {
	count := func() string { return a.progressNow().count() }
	switch {
	case card.Size == cardLarge:
		a.cardTitle("Progress", count, a.look.muted)
		ui.Column().Style(s.Margin(stepsOver, 0, 0, 0)).Children(a.steps)
	case card.Size == cardMedium:
		a.cardTitle("Progress", count, a.look.muted)
		ui.Row().Style(s.Height(stepRow), s.Margin(stepsOver, 0, 0, 0), s.Gap(gapLoose)).Children(a.stepUnderWay)
	case card.Place == placeComposer:
		ui.Row().Style(s.Height(s.Fill), s.Gap(gapLoose)).Children(func() {
			a.stepUnderWay()
			ui.Text(count).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true), s.NoShrink(true), s.FontFeatures("tnum"))
		})
	default:
		ui.DynamicOn(a.progressNow, func(now progressNow) {
			a.cardFigure("Progress", fmt.Sprint(now.done), fmt.Sprint("/ ", now.of), a.look.text)
		})
	}
}

// stepUnderWay builds the mark and the label of the step under way.
func (a *App) stepUnderWay() {
	ui.DynamicOn(func() timeline.Step { return a.progressNow().step }, func(st timeline.Step) {
		look := a.stepLook(st)
		ui.Icon(look.mark).Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true), s.TextColor(look.ink))
		ui.Text(st.Label).Style(s.FontSize(sizeUI), s.TextColor(look.ink), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
	})
}

// steps builds the steps of the progress, one to a line. More than
// stepsShown scroll, and fade toward an end with more. The one under way
// stands in the middle, and the steps glide on as the Agent does.
func (a *App) steps() {
	list := ui.List(a.numberedSteps, func(n numberedStep) int { return n.at }, func(n numberedStep, _ ui.ListRow) { a.step(n.step) }).RowHeight(stepRow)
	list.RowStyle(s.Width(s.Fill))
	list.Style(s.Height(func() float32 { return float32(min(len(a.semantic().Steps), stepsShown)) * stepRow }))
	place := ui.NewScrollState()
	list.TrackScroll(place)
	fadeMore(list.Element, place, stepRow)
	type reported struct{ now, of int }
	ui.Watch(func() reported {
		steps := a.semantic().Steps
		return reported{stepNow(steps), len(steps)}
	}, func(is, was reported) {
		if was.of == 0 {
			list.ScrollTo(is.now, s.Center)
			return
		}
		list.ScrollTo(is.now, s.Center, foldMotion)
	})
}

// stepLook is how a step looks by its state: its mark, its color, and what
// sets its label apart from the other steps.
type stepLook struct {
	mark   *ui.SVG
	ink    s.Color
	stress s.Attr
}

// stepLook is the look of a step. A done step is struck through, and the
// step under way is set heavier.
func (a *App) stepLook(st timeline.Step) stepLook {
	switch st.State {
	case timeline.StepDone:
		return stepLook{iconDone, a.look.muted, s.Strikethrough(true)}
	case timeline.StepInProgress:
		return stepLook{iconNow, a.look.text, s.FontWeight(s.Weight(weightMedium))}
	case timeline.StepBlocked:
		return stepLook{mark: iconAlert, ink: a.look.warn}
	default:
		return stepLook{mark: iconTodo, ink: a.look.text2}
	}
}

// step builds one step in one line: a mark of its state and its label.
func (a *App) step(st timeline.Step) {
	look := a.stepLook(st)
	ui.Row().Style(s.Height(stepRow), s.Gap(gapLoose)).Children(func() {
		ui.Icon(look.mark).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(look.ink))
		ui.Text(st.Label).Style(s.FontSize(sizeUI), s.TextColor(look.ink), s.SingleLine(true), s.Grow(1), s.MinWidth(0), look.stress)
	})
}

// stepsWhole builds the details of the progress: every step with its whole
// text, over as many lines as it takes.
func (a *App) stepsWhole() {
	ui.ScrollView().Style(s.MaxHeight(stepsTall)).Children(func() {
		ui.Column().Style(s.Padding(menuPad), s.Gap(stepGap)).Children(func() {
			ui.For(a.numberedSteps, func(n numberedStep) numberedStep { return n }, func(n numberedStep) {
				look := a.stepLook(n.step)
				ui.Row().Style(s.Gap(gapLoose), s.NoShrink(true), s.Align(s.Start)).Children(func() {
					ui.Icon(look.mark).Style(s.Width(iconSize), s.Height(sizeUI*stepLine), s.NoShrink(true), s.TextColor(look.ink))
					ui.Text(n.step.Label).Style(s.FontSize(sizeUI), s.LineHeight(stepLine), s.TextColor(look.ink), s.Grow(1), s.MinWidth(0), look.stress)
				})
			})
		})
	})
}
