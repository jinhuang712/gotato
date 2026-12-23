package window

import "github.com/egoist/mygo/ui"

// finder is the find field of the conversation: whether it shows, what it
// looks for, and which match is current, counted from the first and
// wrapping around both ends.
type finder struct {
	kit

	prefs *preferences
	// leave gives the focus to what is under the field as it closes.
	leave func()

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
func newFinder(k kit, prefs *preferences, leave func()) finder {
	return finder{
		kit: k, prefs: prefs, leave: leave,
		open: ui.NewSignal(false), query: ui.NewSignal(""), words: ui.NewSignal(false),
		at: ui.NewSignal(0), moves: ui.NewSignal(0), target: ui.NewSignal(findTarget{}),
	}
}

// show shows the find field and gives it the focus.
func (f *finder) show() {
	f.open.Set(true)
	f.move(0)
	if f.field.Valid() {
		f.field.Focus()
	}
}

// showIn shows the find field with the text a search looked for, and goes to
// the match in target once its conversation is read.
func (f *finder) showIn(target findTarget, text string) {
	f.target.Set(target)
	f.words.Set(true)
	f.query.Set(text)
	f.at.Set(0)
	f.open.Set(true)
}

// close hides the find field and gives the composer the focus.
func (f *finder) close() {
	f.open.Set(false)
	f.query.Set("")
	f.words.Set(false)
	f.at.Set(0)
	f.target.Set(findTarget{})
	f.leave()
}
