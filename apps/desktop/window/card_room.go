package window

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"
)

// followRoom works out which cards give way as the room of the window changes.
func (v *cardsView) followRoom() {
	v.squeezed = ui.NewMemoFunc(v.squeezedCards, slices.Equal[[]string])
}

// keepCards keeps the arrangement of the cards that the one named was dropped in.
func (v *cardsView) keepCards(cards []CardPref, name string) {
	v.sized.Set(name)
	v.a.prefs.change(func(p *Prefs) { p.Cards = slices.Clone(cards) })
	if v.a.prefs.Peek().card(name).Place == placeSidebar {
		v.a.room.openOverview()
	}
}

// folded reports whether a card stands at its small size, whatever size the
// person gave it: over the composer for want of room, and the progress for want
// of a plan or, over the composer, of steps to do.
func (v *cardsView) folded(c CardPref) bool {
	return v.smallOnly(c) || c.Place == placeComposer && v.isSqueezed(c.Name)
}

// standing is a card at the size it stands at for now, which a folded one does
// not keep.
func (v *cardsView) standing(c CardPref) CardPref {
	if v.folded(c) {
		c.Size = cardSmall
	}
	return c
}

// smallOnly reports whether a card has no other size than the small one for
// now. One that only gave way to others has, and opens when the person asks.
func (v *cardsView) smallOnly(c CardPref) bool {
	if c.Name == cardProgress && (v.a.convs.planCleared() || c.Place == placeComposer && v.a.convs.plan().state == planDone) {
		return true
	}
	return c.Place == placeComposer && v.a.room.low()
}

// isSqueezed reports whether a card stands as one line for want of room.
func (v *cardsView) isSqueezed(name string) bool {
	return slices.Contains(v.squeezed.Get(), name)
}

// squeezedCards are the large cards over the composer that stand as one line
// for now, since with all of them open the conversation and the composer would
// have no room. The last ones give way first, and the one that the person sized
// or put there last stays open the longest.
func (v *cardsView) squeezedCards() []string {
	free, wide := v.a.room.freeOverComposer(), float32(columnWidth)
	var open []string
	var talls []float32
	tall := float32(0)
	for _, c := range v.a.lift.arranged() {
		if c.Place != placeComposer || c.Size == cardSmall || v.smallOnly(c) || !v.speaks(c.Name) {
			continue
		}
		open = append(open, c.Name)
		talls = append(talls, v.cardSize(c, wide).Height+overviewGap)
		tall += talls[len(talls)-1]
	}
	last := cmp.Or(v.a.lift.name.Get(), v.sized.Get())
	var out []string
	for i, name := range slices.Backward(open) {
		if tall > free && name != last {
			out = append(out, name)
			tall -= talls[i]
		}
	}
	return out
}
