package window

import (
	"fmt"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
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
	// stepLine is the line height of an expanded step.
	stepLine = 1.4
)

// semantic is what the Agent reported in the open conversation, and none
// in a new one. A binding that calls it follows the conversation's Events.
func (c *conversations) semantic() timeline.Semantic {
	if cv := c.current(); cv != nil {
		return cv.shown().Semantic
	}
	return timeline.Semantic{}
}

// numberedStep is a step of the progress with its place among the steps,
// which keys its row.
type numberedStep struct {
	at   int
	step contract.Step
}

// numberedSteps is the steps of the open conversation, each with its place.
func (c *conversations) numberedSteps() []numberedStep {
	steps := c.semantic().Steps
	out := make([]numberedStep, len(steps))
	for i, st := range steps {
		out[i] = numberedStep{i, st}
	}
	return out
}

// stepNow is the place of the step under way, or else of the first one that
// is not done, or of the last.
func stepNow(steps []contract.Step) int {
	for i, st := range steps {
		if st.State == contract.StepInProgress {
			return i
		}
	}
	for i, st := range steps {
		if st.State != contract.StepDone {
			return i
		}
	}
	return max(0, len(steps)-1)
}

// progressNow is what a card of the progress says in one line: the step
// under way, the steps done, and how many there are.
type progressNow struct {
	step     contract.Step
	done, of int
}

// progressNow reads the progress of the open conversation.
func (c *conversations) progressNow() progressNow { return progressOf(c.semantic()) }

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
func (v *cardsView) progressCard(card CardPref) cardFace {
	return cardFace{
		title: "Progress",
		body: func() {
			ui.DynamicOn(v.a.convs.planCleared, func(cleared bool) {
				if cleared {
					v.clearedFace(card)
					return
				}
				v.progressFace(card)
			})
		},
	}
}

// progressBody is the height of what a medium or large card of the progress
// shows under its title.
func (v *cardsView) progressBody(c CardPref) float32 {
	steps := 1
	if c.Size == cardLarge {
		steps = min(len(v.a.convs.semantic().Steps), stepsShown)
	}
	return stepsOver + float32(steps)*stepRow
}

// progressLine is the width of what the small card over the composer says.
func (v *cardsView) progressLine() float32 {
	if v.a.convs.planCleared() {
		return textWidth(v.earlierCount(), sizeUI)
	}
	now := v.a.convs.progressNow()
	return textWidth(now.step.Label, sizeUI) + gapLoose + textWidth(now.count(), sizeCaption)
}

// planCleared reports whether no plan stands in the open conversation and
// earlier ones remain. Its card then is the way to them.
func (c *conversations) planCleared() bool {
	cv := c.current()
	if cv == nil {
		return false
	}
	shown := cv.shown()
	return len(shown.Semantic.Steps) == 0 && len(shown.EarlierPlans) > 0
}

// earlierPlans are the plans before the present one, the newest first.
func (c *conversations) earlierPlans() []timeline.Plan {
	if cv := c.current(); cv != nil {
		return cv.shown().EarlierPlans
	}
	return nil
}

// earlierCount says how many earlier plans there are.
func (v *cardsView) earlierCount() string {
	return plural(len(v.a.convs.earlierPlans()), "earlier plan")
}

// clearedFace builds what the card shows while no plan stands, which is small.
func (v *cardsView) clearedFace(card CardPref) {
	a := v.a
	if card.Place == placeComposer {
		ui.Row().Style(s.Height(s.Fill)).Children(func() {
			ui.Text(v.earlierCount).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.SingleLine(true))
		})
		return
	}
	ui.DynamicOn(func() int { return len(a.convs.earlierPlans()) }, func(n int) { a.cardFigure("Progress", strconv.Itoa(n), "earlier", a.look.text) })
}

// progressFace builds what the card of the progress shows at its size. Over
// the composer the small one says the step under way in place of its name.
func (v *cardsView) progressFace(card CardPref) {
	a := v.a
	count := func() string { return a.convs.progressNow().count() }
	switch {
	case card.Size == cardLarge:
		a.cardTitle("Progress", count, a.look.muted)
		ui.Column().Style(s.Margin(stepsOver, 0, 0, 0)).Children(v.steps)
	case card.Size == cardMedium:
		a.cardTitle("Progress", count, a.look.muted)
		ui.Row().Style(s.Height(stepRow), s.Margin(stepsOver, 0, 0, 0), s.Gap(gapLoose)).Children(func() { v.stepUnderWay(card) })
	case card.Place == placeComposer:
		ui.Row().Style(s.Height(s.Fill), s.Gap(gapLoose)).Children(func() {
			v.stepUnderWay(card)
			ui.Text(count).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true), s.NoShrink(true), s.FontFeatures("tnum"))
		})
	default:
		ui.DynamicOn(a.convs.progressNow, func(now progressNow) {
			a.cardFigure("Progress", strconv.Itoa(now.done), fmt.Sprint("/ ", now.of), a.look.text)
		})
	}
}

// stepUnderWay shows the step with its status mark unless the card already has a mark on this line.
func (v *cardsView) stepUnderWay(card CardPref) {
	ui.DynamicOn(func() contract.Step { return v.a.convs.progressNow().step }, func(st contract.Step) {
		look := v.stepLook(st)
		if card.Size == cardMedium {
			v.a.mark(look.mark, look.ink, iconSize)
		}
		ui.Text(st.Label).Style(s.FontSize(sizeUI), s.TextColor(look.ink), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
	})
}

// steps builds the steps of the progress, one to a line. More than
// stepsShown scroll, and fade toward an end with more. The one under way
// stands in the middle, and the steps glide on as the Agent does.
func (v *cardsView) steps() {
	a := v.a
	list := ui.List(a.convs.numberedSteps, func(n numberedStep) int { return n.at }, func(n numberedStep, _ ui.ListRow) { v.step(n.step) }).RowHeight(stepRow)
	list.RowStyle(s.Width(s.Fill))
	list.Style(s.Height(func() float32 { return float32(min(len(a.convs.semantic().Steps), stepsShown)) * stepRow }))
	place := ui.NewScrollState()
	list.TrackScroll(place)
	fadeMore(list.Element, place, stepRow)
	type reported struct{ now, of int }
	ui.Watch(func() reported {
		steps := a.convs.semantic().Steps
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
func (v *cardsView) stepLook(st contract.Step) stepLook {
	a := v.a
	switch st.State {
	case contract.StepDone:
		return stepLook{iconDone, a.look.muted, s.Strikethrough(true)}
	case contract.StepInProgress:
		return stepLook{iconNow, a.look.text, s.FontWeight(s.Weight(weightMedium))}
	case contract.StepBlocked:
		return stepLook{mark: iconAlert, ink: a.look.warn}
	default:
		return stepLook{mark: iconTodo, ink: a.look.text2}
	}
}

// step builds one step in one line: a mark of its state and its label.
func (v *cardsView) step(st contract.Step) {
	look := v.stepLook(st)
	ui.Row().Style(s.Height(stepRow), s.Gap(gapLoose)).Children(func() {
		ui.Icon(look.mark).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(look.ink))
		ui.Text(st.Label).Style(s.FontSize(sizeUI), s.TextColor(look.ink), s.SingleLine(true), s.Grow(1), s.MinWidth(0), look.stress)
	})
}
