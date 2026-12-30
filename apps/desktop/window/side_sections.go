package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// sectionStarts gives the first key of each visible section. The toolbar
// owns the first divider. Keeping boundaries out of sideItem lets a card
// move across a boundary without losing an in-progress rename.
func sectionStarts(items []sideItem) []string {
	var starts []string
	var last itemKind
	for _, it := range items {
		if it.kind == itemMore {
			break
		}
		if len(starts) == 0 || it.startsSection(last) {
			starts = append(starts, it.key)
			last = it.kind
		}
	}
	return starts
}

// startsSection compares a line with the start of the current section.
// Rows belong to their header except where an ungrouped list follows Pinned.
func (it sideItem) startsSection(last itemKind) bool {
	switch it.kind {
	case itemRow:
		return last == itemPinned && !it.pinned
	case itemFolder:
		return last != itemFolder || it.path == ""
	default:
		return it.kind != last
	}
}

// lineTop is how far under the top of a line the hairline over its section
// stands: in the room over a header, or halfway between two cards.
func (it sideItem) lineTop() float32 {
	if it.kind == itemRow {
		return -(sideRowGap + cardBelow) / 2
	}
	return headTopUsual / 2
}

// sectionLine builds the hairline between two sections, top under the top of what
// holds it. It takes no room and no input.
func sectionLine(top float32) ui.Element {
	return ui.Box().IgnoreInput(true).Style(style.Position(style.Absolute), style.Top(top),
		style.Left(rowPad), style.Right(rowPad), style.Height(1), style.Background(colors.line))
}

// toolbarLine builds the hairline between the toolbar and the list, while the list
// has a section. It stands in the room under the toolbar's buttons, so the list
// scrolls under it and keeps its height.
func toolbarLine(starts ui.Reader[[]string]) {
	ui.Box().Style(style.Height(0), style.NoShrink(true), style.Margin(0, sidePad)).Children(func() {
		sectionLine(-sidePad / 2).Hidden(func() bool { return len(starts.Get()) == 0 })
	})
}
