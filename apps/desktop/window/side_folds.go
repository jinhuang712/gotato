package window

import (
	"maps"

	"github.com/egoist/mygo/ui"
)

// listFolds are which groups of the list are folded. Those of the whole list are in
// the preferences. A filtered list starts with every group open, and each filter has
// folds of its own, which the window forgets as it closes.
type listFolds struct {
	prefs *preferences
	// filtered are the folds of each filter, by its value of Show, in the fields of
	// Prefs that hold those of the whole list. The other fields are empty.
	filtered *ui.Signal[map[string]Prefs]
}

func newListFolds(prefs *preferences) listFolds {
	return listFolds{prefs: prefs, filtered: ui.NewSignalFunc[map[string]Prefs](nil, nil)}
}

// shown is the Prefs with the folds of the list that shows. A binding that calls it
// follows both.
func (f *listFolds) shown() Prefs {
	p := f.prefs.Get()
	if show := viewShow.value(p); show != showAll {
		own := f.filtered.Get()[show]
		p.Folded, p.Days, p.PinnedFolded = own.Folded, own.Days, own.PinnedFolded
	}
	return p
}

// change makes an edit of the folds of the list that shows.
func (f *listFolds) change(edit func(p *Prefs)) {
	show := viewShow.value(f.prefs.Peek())
	if show == showAll {
		f.prefs.change(edit)
		return
	}
	own := f.filtered.Peek()[show].clone()
	edit(&own)
	filtered := maps.Clone(f.filtered.Peek())
	put(&filtered, show, own)
	f.filtered.Set(filtered)
}
