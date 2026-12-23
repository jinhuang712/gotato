package window

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The measures shrink to fit reckons with, in points and in rows.
const (
	// cardTextWidth is the room the lines under a card's title have for
	// their text.
	cardTextWidth = sidebarWidth - 2*sidePad - 2*rowPad - rowIndent
	// fitStepsMost is the most steps a chosen size has down from it.
	fitStepsMost = 5
	// fitRowsMost is the most conversations the list reckons the height of:
	// more than these fit no sidebar at any size, so they are not reckoned.
	fitRowsMost = 200
	// shapedMost is how many texts the list remembers the height of.
	shapedMost = 512
)

// fitting is the sidebar's shrink to fit: the folds its cards are drawn at,
// which is all the cards follow, and what settles them.
type fitting struct {
	kit

	prefs *preferences
	side  *sidebar

	shown *ui.Signal[fitFolds]
	model tieredFit
	// wake moves on once the cards may step up again, since nothing else
	// may change by then to settle them, and cancel ends the wait for it.
	wake   *ui.Signal[int]
	cancel func()
	// shaped is how tall each line of a card came out, by what it shows.
	shaped map[cardLine]float32
	// last is what the folds were last settled for, and drawn tells how tall
	// the list's lines are together as they were last laid out.
	last  fitInput
	drawn func() float32
}

// newFitting returns a fit that has settled nothing.
func newFitting(k kit, prefs *preferences, side *sidebar) fitting {
	return fitting{kit: k, prefs: prefs, side: side, shown: ui.NewSignal(fitFolds{}), wake: ui.NewSignal(0), cancel: func() {}, shaped: map[cardLine]float32{}, drawn: func() float32 { return 0 }}
}

// folds are the folds the cards are drawn at: every card at the chosen size,
// or a step down from it while they shrink to fit. A binding that calls it
// follows the choice and the fit.
func (f *fitting) folds() fitFolds {
	p := f.prefs.Get()
	largest := foldOf(viewSize.value(p))
	if !p.SideFit {
		return fitFolds{others: largest, pinned: largest}
	}
	steps, shown := foldSteps(largest.busy), f.shown.Get()
	// A fold can be larger than the chosen size for a moment after the choice
	// went down, and is no step at all before the first fit.
	if !slices.Contains(steps, shown.others) {
		shown.others = largest
	}
	if !slices.Contains(steps, shown.pinned) {
		shown.pinned = largest
	}
	return shown
}

// fitInput is what a fit rests on: the choice, the room the list has, how
// tall the list is at each step, and how many waits after a step down have
// ended, each of which settles the folds anew.
type fitInput struct {
	on      bool
	largest string
	room    float32
	heights fitHeights
	woken   int
}

// follow settles the folds of the cards as the list, what its cards show,
// its room or the choice changes, and once a wait after a step down ends.
func (f *fitting) follow(list ui.Element, items *ui.Memo[[]sideItem], tick *ui.Signal[int]) {
	c := ui.Current()
	size := list.Size()
	ui.OnCleanup(func() { f.cancel() })
	ui.Watch(func() fitInput {
		p := f.prefs.Get()
		in := fitInput{on: p.SideFit, largest: viewSize.value(p), room: size.Get().Height, woken: f.wake.Get()}
		if in.on && in.room > 0 {
			in.heights = f.heights(c, items.Get(), in.largest, tick)
		}
		return in
	}, func(in, _ fitInput) { f.refit(c, in) })
}

// refit settles the folds for an input, and waits for the moment the cards
// may step up again.
func (f *fitting) refit(c *ui.Context, in fitInput) {
	f.cancel()
	f.cancel, f.last = func() {}, in
	if !in.on {
		f.model = tieredFit{}
		return
	}
	if in.room <= 0 {
		return
	}
	now := c.Now()
	f.model.settle(in.largest, in.heights, in.room, now)
	f.shown.Set(fitFolds{others: f.model.others.fold, pinned: f.model.pinned.fold})
	if at, waits := f.model.growsAgain(now); waits {
		f.cancel = c.After(at.Sub(now), func() { f.wake.Set(f.wake.Peek() + 1) })
	}
}

// heights reckons how tall the list is at each step down from the largest
// size, its pinned group apart from the rest. A binding that calls it follows
// what the cards show.
func (f *fitting) heights(c *ui.Context, items []sideItem, largest string, tick *ui.Signal[int]) fitHeights {
	var h fitHeights
	steps := foldSteps(largest)
	long := unpinnedRows(items) > fitRowsMost
	for at, it := range items {
		group := &h.others
		if it.pinned || it.kind == itemPinned {
			group = &h.pinned
		} else if long {
			continue
		}
		for i, step := range steps {
			group[i] += f.rowTall(c, it, step, tick) + gapAfter(at, len(items))
		}
	}
	if long {
		for i := range h.others {
			h.others[i] = tooTall
		}
	}
	return h
}

// tooTall is how tall the list counts as when it holds more conversations
// than fit any sidebar, in points.
const tooTall = 1e9

// unpinnedRows is how many conversations the list shows under no pin.
func unpinnedRows(items []sideItem) int {
	rows := 0
	for _, it := range items {
		if it.kind == itemRow && !it.pinned {
			rows++
		}
	}
	return rows
}

// gapAfter is the room after the line at a place among count lines.
func gapAfter(at, count int) float32 {
	if at == count-1 {
		return 0
	}
	return sideRowGap
}

// rowTall is how tall a line of the list is at a fold.
func (f *fitting) rowTall(c *ui.Context, it sideItem, fold cardFold, tick *ui.Signal[int]) float32 {
	if it.kind != itemRow {
		return headTall(it)
	}
	return f.cardTall(c, it, fold, tick)
}

// headTall is how tall a line of the list is that is no conversation: the
// header of a group, or the line of the hidden ones.
func headTall(it sideItem) float32 {
	switch {
	case it.kind == itemMore:
		return rowHeight + noteMargin
	case it.first:
		return headHeight + headTopFirst
	}
	return headHeight + headTop
}

// cardTall is how tall the card of a line of the list is at a fold.
func (f *fitting) cardTall(c *ui.Context, it sideItem, fold cardFold, tick *ui.Signal[int]) float32 {
	src := f.side.cardSourceOf(it, tick)
	tall := float32(cardBelow + 2*rowPadY + titleTall)
	for _, line := range src.facts(src.sizeIn(fold)).lines {
		if line.kind != lineNone {
			tall += lineOver(line.kind) + f.lineTall(c, line)
		}
	}
	return tall
}

// lineTall is how tall the text of a line under a card's title comes out.
func (f *fitting) lineTall(c *ui.Context, line cardLine) float32 {
	if tall, ok := f.shaped[line]; ok {
		return tall
	}
	if len(f.shaped) >= shapedMost {
		clear(f.shaped)
	}
	tall := c.ShapeText(line.text, style.Of(f.lineLook(line.kind, noGround), style.LineHeight(lineTall)), cardTextWidth).Height
	f.shaped[line] = tall
	return tall
}

// lineOver is the room over a line under a card's title.
func lineOver(kind lineKind) float32 {
	if kind == linePlace {
		return underGap - placeRaise
	}
	return underGap
}

// lineLook is how the text of a line under a card's title looks. ink is the
// color of the card's state.
func (f *fitting) lineLook(kind lineKind, ink style.Color) style.Attr {
	switch kind {
	case linePlace:
		return style.Of(style.FontSize(sizeFolder), style.TextColor(f.look.muted), style.SingleLine(true))
	case lineState:
		return style.Of(style.FontSize(sizeCaption), style.TextColor(ink), style.FontWeight(style.Weight(weightMedium)), style.SingleLine(true))
	case lineText:
		return style.Of(style.FontSize(sizeCaption), style.TextColor(f.look.text2), style.MaxLines(textLines))
	}
	return style.Of(style.FontSize(sizeCaption), style.TextColor(f.look.muted), style.SingleLine(true))
}

// setOn turns shrink to fit on or off.
func (f *fitting) setOn(on bool) {
	p := f.prefs.Peek()
	if p.SideFit == on {
		return
	}
	p.SideFit = on
	f.prefs.keep(p)
}
