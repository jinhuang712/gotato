package window

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of the find field, in points.
const (
	// findWidth is the width of the field's text, and findInset the room
	// between the field and the corner of the conversation.
	findWidth  = 200
	findInset  = 12
	findHeight = controlHeight + gapTight
)

// findBar builds the find field, floating at the upper right of the
// conversation, while it is open: what it looks for, the count of the
// matches, and Close. Enter goes to the next match, Shift+Enter to the one
// before, and Escape closes it.
func (a *App) findBar(hits *ui.Memo[[]findHit]) {
	ui.Show(a.find.open, func() {
		bar := ui.Row().Key("find").Style(s.Position(s.Absolute), s.Top(findInset), s.Right(findInset), s.Height(findHeight), s.Padding(0, padControl, 0, padControl), s.Gap(gapTight))
		a.floating(bar, radiusControl)
		bar.Children(func() {
			ui.TextInputBase(a.find.query).Placeholder("Find in the conversation").OnTextKey(a.findKey).OnChange(func() {
				a.find.target.Set(findTarget{})
				a.find.words.Set(false)
				a.find.at.Set(0)
				a.moveFind(0)
			}).Key("find-field").Ref(&a.find.field).AutoFocus().Style(s.Width(findWidth), s.FontSize(sizeUI))
			ui.Show(func() bool { return a.find.query.Get() != "" }, func() {
				a.labelOf(func() string {
					return findCount(a.find.at.Get(), len(hits.Get()))
				}).Style(s.FontFeatures("tnum"), s.NoShrink(true))
			})
			a.iconButton("find-close", iconClose, "Close").Style(s.Width(controlHeight-gapTight), s.Height(controlHeight-gapTight)).OnClick(a.closeFind)
		})
	})
}

// findCount says which match is current, of how many.
func findCount(at, count int) string {
	if count == 0 {
		return "No matches"
	}
	return fmt.Sprintf("%d of %d", wrapAt(at, count)+1, count)
}

// findKey takes the keys of the find field: Enter and Shift+Enter move
// between the matches, and Escape closes the field.
func (a *App) findKey(k ui.TextKey) bool {
	switch {
	case k.Key == ui.KeyEnter && k.Mods == 0:
		a.moveFind(1)
	case k.Key == ui.KeyEnter && k.Mods == ui.Shift:
		a.moveFind(-1)
	case a.keys["escape"].matches(k.Key, k.Mods):
		a.closeFind()
	default:
		return false
	}
	return true
}
