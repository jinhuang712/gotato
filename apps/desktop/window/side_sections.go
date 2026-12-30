package window

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The room over a line of the list, in points: over the first line of a section,
// over the list's first line, which has the room under the toolbar too, and over
// a header that follows the conversations of another group.
const (
	sectionRoom = 20
	firstRoom   = sectionRoom - sidePad
	groupRoom   = 6
)

// The two tiles over a section, in points. Each is a tile of a Workspace's grid:
// its side, its corner and the gap after it. tilesRise is how far their top stands
// over the end of the room, halfway between the words over and under them.
const (
	tileSide   = 3
	tileCorner = 0.75
	tileGap    = 1
	tilesRise  = 12
	tileAlpha  = 0.3
)

// tileInk is the quiet ink of the two tiles.
var tileInk = style.LightDark(lightColors.text.Alpha(tileAlpha), darkColors.text.Alpha(tileAlpha))

// lineGap is the room over a line of the list, and whether a section starts there.
type lineGap struct {
	room   float32
	starts bool
}

// lineGaps gives the lines that have room over them, by key. Keeping the room out
// of sideItem lets a card move across a boundary without losing an in-progress
// rename.
func lineGaps(items []sideItem) map[string]lineGap {
	gaps := map[string]lineGap{}
	starts := sectionStarts(items)
	for i, it := range items {
		switch {
		case !slices.Contains(starts, it.key):
			if it.heads() && items[i-1].kind == itemRow {
				gaps[it.key] = lineGap{room: groupRoom}
			}
		case i == 0:
			gaps[it.key] = lineGap{firstRoom, true}
		default:
			gaps[it.key] = lineGap{sectionRoom, true}
		}
	}
	return gaps
}

// sectionStarts gives the first key of each visible section.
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

// partSections gives a line of the list, whose element is el, the room over it,
// and draws the two tiles in the room over a section, in the middle of the list.
func partSections(el ui.Element, gap func() lineGap) {
	el.Style(style.Dynamic(func() style.Attr { return style.Padding(gap().room, 0, 0, 0) }))
	ui.Row().IgnoreInput(true).Hidden(func() bool { return !gap().starts }).
		Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Justify(style.Center), style.Gap(tileGap),
			style.Dynamic(func() style.Attr { return style.Top(gap().room - tilesRise) })).
		Children(func() {
			for range 2 {
				ui.Box().Style(style.Width(tileSide), style.Height(tileSide), style.Radius(tileCorner), style.Background(tileInk))
			}
		})
}
