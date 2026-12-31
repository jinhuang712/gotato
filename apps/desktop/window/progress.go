package window

import (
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
)

// progressTitle names the card of the Agent's progress.
const progressTitle = "Progress"

// The squares of a plan, one to a step in a line: the largest that fit, for a small
// card and for the end of a line.
var (
	planSquares     = []squareGrid{{side: 10, gap: 3, rows: 1}, titleSteps, tagSteps}
	planLineSquares = []squareGrid{titleSteps, tagSteps}
	titleSteps      = squareGrid{side: 6, gap: 2, rows: 1}
	tagSteps        = squareGrid{side: stepSize, gap: stepGap, rows: 1}
)

// planTagRoom is the most room the squares take in a tag, in points, where they are
// as many as in a conversation's card.
const planTagRoom = stepsMost*(stepSize+stepGap) - stepGap

// planTitleRoom is the room the squares have in the title of a medium card, between
// its name with the action and the count at its longest, so that the squares stay as
// they are while the plan goes on.
func planTitleRoom(steps outOf) float32 {
	taken := cardIconSlot + textWidth(progressTitle, sizeCaption) + gapTight + iconSmall + textWidth(outOf{steps.all, steps.all}.spaced(), sizeCaption)
	return inside(overviewWidth-2*overviewPad) - taken - 3*kindApart
}

// inTag is the room the squares have in a tag, whatever the plan.
func inTag(outOf) float32 { return planTagRoom }

// inSmall is the room the squares have in a small card, whatever the plan.
func inSmall(outOf) float32 { return smallRoom }

// planGrid is the grid that a plan is drawn in, and the squares that are filled and
// that there are. A plan with too many steps for the smallest grid fills its share.
func planGrid(steps outOf, room float32, grids []squareGrid) (squareGrid, outOf) {
	for _, g := range grids {
		if g.holds(room) >= steps.all {
			g.columns = steps.all
			return g, steps
		}
	}
	g := grids[len(grids)-1]
	g.columns = g.holds(room)
	return g, stepSquares(steps, g.columns)
}

// planSteps builds the steps of the plan as squares, the done ones filled, in the
// room there is for them.
func (v *cardsView) planSteps(room func(outOf) float32, grids []squareGrid) {
	ui.DynamicOn(func() outOf { return v.a.convs.plan().count() }, func(steps outOf) {
		if steps.all == 0 {
			return
		}
		g, squares := planGrid(steps, room(steps), grids)
		g.box(func(g squareGrid, p *ui.Painter, r ui.Rect) {
			for i := range squares.all {
				ink := stepToCome
				if i < squares.n {
					ink = colors.running
				}
				g.fill(p, r, i, 0, ink)
			}
		})
	})
}

// planTag is the width of the squares in a tag.
func planTag(steps outOf) float32 {
	g, _ := planGrid(steps, planTagRoom, []squareGrid{tagSteps})
	return g.span(g.columns)
}

// progressCard is the card of the Agent's progress: how many steps are
// done, a square to a step, from the medium size on the step under way, and in the
// large one every step. Over the composer the large one is its header alone once every
// step is done. A click opens the steps with their whole text.
func progressCard() cardKind {
	return cardKind{
		name: cardProgress, title: progressTitle, icon: iconChecklist, place: placeComposer, size: cardLarge,
		speaks: func(a *App) bool { return len(a.convs.plan().steps) > 0 || a.convs.planCleared() },
		body: func(a *App, _ *conversation, card CardPref) {
			ui.DynamicOn(a.convs.planCleared, func(cleared bool) {
				if cleared {
					a.cards.clearedFace(card)
					return
				}
				a.cards.progressFace(card)
			})
		},
		tall: func(a *App, card CardPref, _ float32) float32 { return a.cards.progressBody(card) },
		line: func(a *App) float32 { return a.cards.progressLine() },
		page: cardPage{view: func(a *App, _ *conversation, _ string) chartView { return newProgressView(a.convs, a.now) }},
	}
}

// headerOnly reports whether a card is the large progress over the composer with
// every step done, which shows its header and no steps. A binding that calls it
// follows the plan.
func (v *cardsView) headerOnly(c CardPref) bool {
	return c.Name == cardProgress && c.Place == placeComposer && c.Size == cardLarge && v.a.convs.plan().state == planDone
}

// progressBody is the height of what a medium or large card of the progress
// shows under its title.
func (v *cardsView) progressBody(c CardPref) float32 {
	if v.headerOnly(c) {
		return 0
	}
	steps := 1
	if c.Size == cardLarge {
		steps = min(len(v.a.convs.plan().steps), stepsShown)
	}
	return stepsOver + float32(steps)*stepRow
}

// progressLine is the width of what the small card over the composer says.
func (v *cardsView) progressLine() float32 {
	if v.a.convs.planCleared() {
		return textWidth(v.earlierCount(), sizeUI)
	}
	now := v.a.convs.plan()
	return textWidth(now.inLine().Label, sizeUI) + gapLoose + planTag(now.count()) + gapLoose + textWidth(now.count().spaced(), sizeCaption)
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
			ui.Text(v.earlierCount).Style(s.FontSize(sizeUI), s.TextColor(colors.text2), s.SingleLine(true))
			expandHint().Style(s.Margin(0, 0, 0, gapTight))
		})
		return
	}
	ui.DynamicOn(func() int { return len(a.convs.earlierPlans()) }, func(n int) { cardFigure(progressTitle, grouped(n), "earlier", colors.text) })
}

// progressFace builds what the card of the progress shows at its size. Over
// the composer the small one says the step under way, or that all are done, in
// place of its name.
func (v *cardsView) progressFace(card CardPref) {
	a := v.a
	count := func() string { return a.convs.plan().count().spaced() }
	switch {
	case card.Size == cardLarge:
		done := ui.NewMemo(func() bool { return v.headerOnly(card) })
		headLineOf(func() string {
			if done.Get() {
				return a.convs.plan().heading()
			}
			return progressTitle
		}, func() { figuresOf(count, colors.muted) })
		ui.Show(func() bool { return !done.Get() }, func() {
			ui.Column().Style(s.Margin(stepsOver, 0, 0, 0), cardFades).Children(v.steps)
		})
	case card.Size == cardMedium:
		headLine(progressTitle, func() {
			v.planSteps(planTitleRoom, planLineSquares)
			figuresOf(count, colors.muted)
		})
		ui.Row().Style(s.Height(stepRow), s.Margin(stepsOver, 0, 0, 0), s.Gap(cardMarkGap)).Children(func() { v.stepUnderWay(card, plan.inCard) })
	case card.Place == placeComposer:
		// The line is as high as the card comes to be, and so stays level with
		// the card's mark while the card folds.
		ui.Row().Style(s.Height(controlHeight-2*cardBorder), s.Gap(gapLoose)).Children(func() {
			v.stepUnderWay(card, plan.inLine)
			expandHint()
			v.planSteps(inTag, []squareGrid{tagSteps})
			ui.Text(count).Style(s.FontSize(sizeCaption), s.TextColor(colors.muted), s.SingleLine(true), s.NoShrink(true), s.FontFeatures("tnum"))
		})
	default:
		ui.DynamicOn(func() outOf { return a.convs.plan().count() }, func(now outOf) {
			cardFigure(progressTitle, grouped(now.n), now.after(), colors.text)
		})
		cardFoot(func() { v.planSteps(inSmall, planSquares) })
	}
}

// stepUnderWay shows the step that of reads in the plan, with its status mark
// unless the card already has a mark on this line.
func (v *cardsView) stepUnderWay(card CardPref, of func(plan) contract.Step) {
	ui.DynamicOn(func() contract.Step { return of(v.a.convs.plan()) }, func(st contract.Step) {
		look := stepLookOf(st)
		if card.Size == cardMedium {
			iconIn(look.mark, look.ink, iconSize)
		}
		ui.Text(st.Label).Style(s.FontSize(sizeUI), s.TextColor(look.ink), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
	})
}

// steps builds the steps of the progress, one to a line. More than
// stepsShown scroll, and fade toward an end with more. The one under way
// stands in the middle, and the steps glide on as the Agent does.
func (v *cardsView) steps() {
	a := v.a
	list := ui.List(func() []numberedStep { return a.convs.plan().numbered() }, func(n numberedStep) int { return n.at }, func(n numberedStep, _ ui.ListRow) { stepLine(n.step) }).RowHeight(stepRow)
	list.RowStyle(s.Width(s.Fill))
	list.Style(s.Height(func() float32 { return float32(min(len(a.convs.plan().steps), stepsShown)) * stepRow }))
	place := ui.NewScrollState()
	list.TrackScroll(place)
	fadeMore(list.Element, place, stepRow)
	type reported struct{ now, of int }
	ui.Watch(func() reported {
		now := a.convs.plan()
		return reported{now.cardStep(), len(now.steps)}
	}, func(is, was reported) {
		if was.of == 0 {
			list.ScrollTo(is.now, s.Center)
			return
		}
		list.ScrollTo(is.now, s.Center, foldMotion)
	})
}

// stepLook is how a step looks by its state: its mark, its color, and what
// sets its label apart from the other steps. pastMark and past are the colors of
// its mark and of its label in an earlier plan.
type stepLook struct {
	mark           *ui.SVG
	ink            s.Color
	stress         s.Attr
	pastMark, past s.Color
}

// stepLooks are the looks of a step. A done step is struck through, and the
// step under way is set heavier.
var stepLooks = map[contract.StepState]stepLook{
	contract.StepPending:    {mark: iconTodo, ink: colors.text2, pastMark: colors.muted, past: colors.text},
	contract.StepInProgress: {mark: iconNow, ink: colors.text, stress: s.FontWeight(weightMedium), pastMark: colors.text2, past: colors.text},
	contract.StepBlocked:    {mark: iconAlert, ink: colors.warn, pastMark: colors.warn, past: colors.text},
	contract.StepDone:       {mark: iconDone, ink: colors.muted, stress: s.Strikethrough(true), pastMark: colors.muted, past: colors.text2},
}

// stepLookOf is the look of a step, and that of a pending one for a state the
// window does not know.
func stepLookOf(st contract.Step) stepLook {
	if look, ok := stepLooks[st.State]; ok {
		return look
	}
	return stepLooks[contract.StepPending]
}

// stepLine builds one step in one line: a mark of its state and its label.
func stepLine(st contract.Step) {
	look := stepLookOf(st)
	ui.Row().Style(s.Height(stepRow), s.Gap(cardMarkGap)).Children(func() {
		ui.Icon(look.mark).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(look.ink))
		ui.Text(st.Label).Style(s.FontSize(sizeUI), s.TextColor(look.ink), s.SingleLine(true), s.Grow(1), s.MinWidth(0), look.stress)
	})
}
