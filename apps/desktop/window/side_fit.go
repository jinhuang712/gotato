package window

import (
	"slices"
	"time"
)

// cardFold is a step of shrink to fit: one size for the quiet cards and one
// for the busy ones. Quiet cards fold first, so a card that does something or
// waits for a look keeps its lines longest.
type cardFold struct{ quiet, busy string }

// foldOf is every card at one size.
func foldOf(size string) cardFold { return cardFold{quiet: size, busy: size} }

// size is the size a card in a state is drawn at. A card is quiet while it
// is idle: it neither runs nor holds a result the person has not looked at.
func (f cardFold) size(state cardState) string {
	if state == cardIdle {
		return f.quiet
	}
	return f.busy
}

// foldSteps are the steps from the chosen size down, a size at a time, the
// largest first. Before the busy cards take a smaller size the quiet ones do.
func foldSteps(largest string) []cardFold {
	from := max(0, slices.IndexFunc(sideSizes, func(c choice) bool { return c.value == largest }))
	var steps []cardFold
	for _, c := range sideSizes[from:] {
		if n := len(steps); n > 0 {
			steps = append(steps, cardFold{quiet: c.value, busy: steps[n-1].busy})
		}
		steps = append(steps, foldOf(c.value))
	}
	return steps
}

// The numbers shrink to fit keeps the cards steady with, so that a sidebar
// near its edge does not change shape with every change of a state.
const (
	// fitMargin is the room kept free before the cards grow, in points.
	fitMargin = 16
	// fitSettle is how long the cards stay down after a step down.
	fitSettle = 30 * time.Second
	// fitSlack is how far over its room a list may be and still fit, in
	// points: less than the eye sees.
	fitSlack = 0.5
)

// foldFit keeps the step of one group of cards: the one it draws them at, and
// when and in what room it last stepped down.
type foldFit struct {
	fold   cardFold
	down   bool
	downAt time.Time
	downIn float32
}

// settle moves the fold to the largest of steps at which the cards fit the
// room, where height gives how tall they are at each step. It steps down as
// far as it must at once. It steps up only when the larger step leaves
// fitMargin spare and fitSettle has passed since the last step down, or
// without either once the room is larger than the one it stepped down in:
// what it stepped down for is gone then. It reports whether the fold changed.
func (f *foldFit) settle(steps []cardFold, height func(step int) float32, room float32, now time.Time) bool {
	before := f.fold
	// A fold that is no step is one of another size chosen: start from the
	// largest.
	at := max(0, slices.Index(steps, f.fold))
	from := at
	for at+1 < len(steps) && height(at) > room+fitSlack {
		at++
	}
	if at > from {
		f.down, f.downAt, f.downIn = true, now, room
	} else if spare, ok := f.grows(room, now); ok {
		for larger := range at {
			if height(larger) <= room-spare {
				at = larger
				break
			}
		}
	}
	f.fold = steps[at]
	return f.fold != before
}

// grows reports whether the cards may step up now, and how much room a
// larger step must leave spare.
func (f *foldFit) grows(room float32, now time.Time) (spare float32, ok bool) {
	if f.down && room > f.downIn+fitSlack {
		return 0, true
	}
	if _, waits := f.growsAgain(now); waits {
		return 0, false
	}
	return fitMargin, true
}

// growsAgain is when the cards may step up again, while they stay down after
// a step down.
func (f *foldFit) growsAgain(now time.Time) (time.Time, bool) {
	if !f.down || now.Sub(f.downAt) >= fitSettle {
		return time.Time{}, false
	}
	return f.downAt.Add(fitSettle), true
}

// fitHeights is how tall the list is at each step of foldSteps: the pinned
// group, and all the rest.
type fitHeights struct {
	pinned, others [fitStepsMost]float32
}

// tieredFit is shrink to fit with the pinned cards kept whole: the others
// fold first, and the list scrolls if that is not enough. The pinned cards
// fold only when Pinned alone is taller than the sidebar, since then the list
// cannot show them all.
type tieredFit struct {
	others, pinned foldFit
}

// settle moves both folds for how tall the list is at each step. It reports
// whether a fold changed.
func (t *tieredFit) settle(largest string, h fitHeights, room float32, now time.Time) bool {
	steps := foldSteps(largest)
	moved := t.pinned.settle(steps, func(i int) float32 { return h.pinned[i] }, room, now)
	above := h.pinned[slices.Index(steps, t.pinned.fold)]
	if t.others.settle(steps, func(i int) float32 { return above + h.others[i] }, room, now) {
		moved = true
	}
	return moved
}

// growsAgain is when the first of the two groups may step up again, while
// either stays down after a step down.
func (t *tieredFit) growsAgain(now time.Time) (time.Time, bool) {
	a, okA := t.others.growsAgain(now)
	b, okB := t.pinned.growsAgain(now)
	switch {
	case okA && okB && b.Before(a), okB && !okA:
		return b, true
	}
	return a, okA
}

// fitFolds are the folds the sidebar draws its cards at: those of the pinned
// cards, and of all the others.
type fitFolds struct{ others, pinned cardFold }

// of is the fold of the card of a line of the list.
func (f fitFolds) of(it sideItem) cardFold {
	if it.pinned {
		return f.pinned
	}
	return f.others
}
