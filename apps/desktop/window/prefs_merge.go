package window

import "slices"

// keptPrefs is Prefs as a file holds them.
type keptPrefs struct {
	Prefs
	// WrapCode, SuggestSize and SideFit are nil in a file that does not name
	// them.
	WrapCode    *bool `json:"wrap_code"`
	SuggestSize *bool `json:"suggest_size"`
	SideFit     *bool `json:"side_fit"`
}

// known is what the file holds, with the value of usual for each one that the
// file does not name or the window does not know.
func (k keptPrefs) known(usual Prefs) Prefs {
	p := k.Prefs
	if !slices.Contains(themes, p.Theme) {
		p.Theme = usual.Theme
	}
	if !slices.Contains(textSizes, p.TextSize) {
		p.TextSize = usual.TextSize
	}
	if !slices.Contains(details, p.Detail) {
		p.Detail = usual.Detail
	}
	if !slices.Contains(zooms, p.Zoom) {
		p.Zoom = usual.Zoom
	}
	p.WrapCode, p.SuggestSize, p.SideFit = usual.WrapCode, usual.SuggestSize, usual.SideFit
	if k.SideFit != nil {
		p.SideFit = *k.SideFit
	}
	if k.WrapCode != nil {
		p.WrapCode = *k.WrapCode
	}
	if k.SuggestSize != nil {
		p.SuggestSize = *k.SuggestSize
	}
	p.Cards = knownCards(p.Cards)
	for _, v := range viewSettings {
		*v.field(&p) = known(v.choices, *v.field(&p), "")
	}
	return p
}

// mergedCards preserves another client's card edits and order when the
// window changed only a card's size or placement.
func mergedCards(before, after, disk Prefs) []CardPref {
	if slices.Equal(before.Cards, after.Cards) {
		return disk.Cards
	}
	if slices.Equal(before.Cards, disk.Cards) {
		return after.Cards
	}
	order := after.layout()
	if slices.EqualFunc(before.layout(), order, func(a, b CardPref) bool { return a.Name == b.Name }) {
		order = disk.layout()
	}
	for i, c := range order {
		order[i] = edited(before.card(c.Name), after.card(c.Name), disk.card(c.Name))
	}
	return order
}

func edited[T comparable](before, after, disk T) T {
	if before == after {
		return disk
	}
	return after
}
