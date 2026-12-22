package window

import "github.com/egoist/mygo/ui"

// finder is the find field of the conversation: whether it shows, what it
// looks for, and which match is current, counted from the first and
// wrapping around both ends.
type finder struct {
	open  *ui.Signal[bool]
	query *ui.Signal[string]
	// words says the field looks for each word of its text apart, as the
	// search that opened the conversation did, until the person types.
	words *ui.Signal[bool]
	at    *ui.Signal[int]
	// moves counts the times the current match changed, each of which
	// brings it into view, and shown is the count of them a view brought
	// into view already.
	moves *ui.Signal[int]
	shown int
	// field is the field, while it shows.
	field ui.Element
	// target is the item of a conversation whose match the field is to go
	// to once that conversation is read, as a search found it.
	target *ui.Signal[findTarget]
}

// findTarget is an item of a conversation, by the IDs of both; the zero one
// is none.
type findTarget struct {
	session, item string
}

// newFinder returns a find field that is closed.
func newFinder() finder {
	return finder{open: ui.NewSignal(false), query: ui.NewSignal(""), words: ui.NewSignal(false), at: ui.NewSignal(0), moves: ui.NewSignal(0), target: ui.NewSignal(findTarget{})}
}

// openFind shows the find field and gives it the focus.
func (a *App) openFind() {
	a.find.open.Set(true)
	a.moveFind(0)
	if a.find.field.Valid() {
		a.find.field.Focus()
	}
}

// closeFind hides the find field and gives the composer the focus.
func (a *App) closeFind() {
	a.find.open.Set(false)
	a.find.query.Set("")
	a.find.words.Set(false)
	a.find.at.Set(0)
	a.find.target.Set(findTarget{})
	a.focusComposer()
}
