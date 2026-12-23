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

// bar builds the find field, floating at the upper right of the
// conversation, while it is open: what it looks for, the count of the
// matches, and Close. Enter goes to the next match, Shift+Enter to the one
// before, and Escape closes it.
func (f *finder) bar(hits *ui.Memo[[]findHit]) {
	a := f.a
	ui.Show(f.open, func() {
		bar := ui.Row().Key("find").Style(s.Position(s.Absolute), s.Top(findInset), s.Right(findInset), s.Height(findHeight), s.Padding(0, padControl, 0, padControl), s.Gap(gapTight))
		a.floating(bar, radiusControl)
		bar.Children(func() {
			ui.TextInputBase(f.query).Placeholder("Find in the conversation").OnTextKey(f.key).OnChange(func() {
				f.target.Set(findTarget{})
				f.words.Set(false)
				f.at.Set(0)
				f.move(0)
			}).Key("find-field").Ref(&f.field).AutoFocus().Style(s.Width(findWidth), s.FontSize(sizeUI))
			ui.Show(func() bool { return f.query.Get() != "" }, func() {
				a.labelOf(func() string {
					return findCount(f.at.Get(), len(hits.Get()))
				}).Style(s.FontFeatures("tnum"), s.NoShrink(true))
			})
			a.iconButton("find-close", iconClose, "Close").Style(s.Width(controlHeight-gapTight), s.Height(controlHeight-gapTight)).OnClick(f.close)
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

// key takes the keys of the find field: Enter and Shift+Enter move
// between the matches, and Escape closes the field.
func (f *finder) key(k ui.TextKey) bool {
	switch {
	case k.Key == ui.KeyEnter && k.Mods == 0:
		f.move(1)
	case k.Key == ui.KeyEnter && k.Mods == ui.Shift:
		f.move(-1)
	case f.a.prefs.keys["escape"].matches(k.Key, k.Mods):
		f.close()
	default:
		return false
	}
	return true
}
