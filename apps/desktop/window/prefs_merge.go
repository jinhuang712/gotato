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

// merged is what the file holds after a window changed its Prefs from before to
// after: what the window did not change stays as disk has it.
//
// [DATA-LOSS] a running window can predate an edit of the command line or of a
// window of another build.
func merged(before, after, disk Prefs) Prefs {
	p := after
	p.Keymap = disk.Keymap
	p.Theme = edited(before.Theme, after.Theme, disk.Theme)
	p.TextSize = edited(before.TextSize, after.TextSize, disk.TextSize)
	p.Detail = edited(before.Detail, after.Detail, disk.Detail)
	p.Zoom = edited(before.Zoom, after.Zoom, disk.Zoom)
	p.WrapCode = edited(before.WrapCode, after.WrapCode, disk.WrapCode)
	p.SuggestSize = edited(before.SuggestSize, after.SuggestSize, disk.SuggestSize)
	p.SizesPutAway = mergedNames(before.SizesPutAway, after.SizesPutAway, disk.SizesPutAway)
	p.SideFit = edited(before.SideFit, after.SideFit, disk.SideFit)
	for _, v := range viewSettings {
		*v.field(&p) = edited(*v.field(&before), *v.field(&after), *v.field(&disk))
	}
	if slices.Equal(before.SideOrder, after.SideOrder) {
		p.SideOrder = disk.SideOrder
	}
	p.Folded = mergedNames(before.Folded, after.Folded, disk.Folded)
	p.Days = mergedMap(before.Days, after.Days, disk.Days)
	p.Pinned = mergedMap(before.Pinned, after.Pinned, disk.Pinned)
	p.PinnedFolded = edited(before.PinnedFolded, after.PinnedFolded, disk.PinnedFolded)
	p.SeenSince = edited(before.SeenSince, after.SeenSince, disk.SeenSince)
	p.Seen = mergedMap(before.Seen, after.Seen, disk.Seen)
	p.RulesLeft = mergedMap(before.RulesLeft, after.RulesLeft, disk.RulesLeft)
	p.Cards = mergedCards(before, after, disk)
	return p
}

// mergedNames is disk without the names the window took out, and with those it
// put in.
func mergedNames(before, after, disk []string) []string {
	out := slices.DeleteFunc(slices.Clone(disk), func(name string) bool {
		return slices.Contains(before, name) && !slices.Contains(after, name)
	})
	for _, name := range after {
		if !slices.Contains(before, name) && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// mergedMap is disk without the keys the window took out, and with the values it
// set.
func mergedMap[V comparable](before, after, disk map[string]V) map[string]V {
	out := map[string]V{}
	for key, value := range disk {
		_, had := before[key]
		if _, has := after[key]; has || !had {
			out[key] = value
		}
	}
	for key, value := range after {
		if old, had := before[key]; !had || old != value {
			out[key] = value
		}
	}
	return out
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
