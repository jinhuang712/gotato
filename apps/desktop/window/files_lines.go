package window

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of a row of a diff, in points: its height, and the widths of a number
// and of the sign.
const (
	diffPitch       = 22
	diffNumberWidth = 39
	diffSignWidth   = 22
)

// noRecordedText stands for a change of which the conversation kept no text.
const noRecordedText = "No recorded diff for this change"

// editTitle says what an edit of the conversation did, over its rows.
func editTitle(edit timeline.FileEdit) string {
	switch edit.Kind {
	case timeline.FileEditCreate:
		return "New file"
	case timeline.FileEditAppend:
		return "Appended text"
	case timeline.FileEditRewrite:
		return "Compared with previous write"
	case timeline.FileEditReplace:
		if edit.ReplaceAll {
			return "Replace all · excerpt"
		}
		return "Edit · excerpt"
	default:
		return noRecordedText
	}
}

// sessionDiff are the rows of every edit that the conversation made to a file.
func sessionDiff(edits []timeline.FileEdit) []diffRow {
	return sessionDiffCached(edits, nil)
}

// sessionDiffCached reuses computed per-edit diff rows across updates so a
// growing edit history does not re-diff every previous edit on the UI thread.
func sessionDiffCached(edits []timeline.FileEdit, cache map[timeline.FileEdit][]diffRow) []diffRow {
	if len(edits) == 0 {
		return []diffRow{{kind: diffNote, text: noRecordedText}}
	}
	var rows []diffRow
	for i, edit := range edits {
		title := editTitle(edit)
		if len(edits) > 1 {
			title = fmt.Sprintf("%d  ·  %s", i+1, title)
		}
		rows = append(rows, diffRow{kind: diffNote, text: title})
		if edit.Kind == timeline.FileEditUnknown {
			continue
		}
		rows = append(rows, cachedEditRows(edit, cache)...)
	}
	return rows
}

func cachedEditRows(edit timeline.FileEdit, cache map[timeline.FileEdit][]diffRow) []diffRow {
	if cache == nil {
		return editRows(edit)
	}
	if er, ok := cache[edit]; ok {
		return er
	}
	er := editRows(edit)
	cache[edit] = er
	return er
}

// editRows are the rows of one edit.
func editRows(edit timeline.FileEdit) []diffRow {
	rows := diffRows(edit.Before, edit.After)
	// An edit may start halfway through a line. Its positions aren't file coordinates.
	if edit.Kind == timeline.FileEditReplace || edit.Kind == timeline.FileEditAppend {
		for i := range rows {
			rows[i].before, rows[i].after = 0, 0
		}
	}
	return rows
}

// diffRows are the rows of a diff of two texts, and words where there are none.
func diffRows(before, after string) []diffRow {
	rows, err := lineDiff(before, after)
	switch {
	case err != nil:
		return noDiff(err)
	case len(rows) == 0:
		return []diffRow{{kind: diffNote, text: "No text changes"}}
	}
	return rows
}

// noDiff says why there is no diff.
func noDiff(err error) []diffRow {
	why := "No local HEAD comparison available"
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		why = "The comparison took too long"
	case errors.Is(err, errDiffLarge):
		why = "Change too large to preview"
	case errors.Is(err, errDiffBinary):
		why = "Preview requires UTF-8 text"
	}
	return []diffRow{{kind: diffNote, text: why}}
}

// reviewLines builds the rows of a diff. The gutters are as wide as the whole file
// needs, and the list scrolls sideways as far as its widest line.
func reviewLines(rows []diffRow) {
	at := make([]int, len(rows))
	var numbers diffGutters
	for i, r := range rows {
		at[i] = i
		if r.before != 0 {
			numbers.before = diffNumberWidth
		}
		if r.after != 0 {
			numbers.after = diffNumberWidth
		}
	}
	code := s.Of(s.Font("monospace"), s.FontSize(sizeCode), s.SingleLine(true))
	width := ui.ShapeText(widestText(rows), code, 0).Width + numbers.before + numbers.after + diffSignWidth + 2*listPad
	list := ui.List(at, func(i int) int { return i }, func(i int, _ ui.ListRow) {
		reviewLine(rows[i], numbers, code)
	})
	list.RowHeight(diffPitch).RowWidth(width).RowStyle(s.Width(s.Fill))
	list.Style(s.Grow(1), s.MinHeight(0), s.Radius(radiusControl))
}

// shown is the text of a row as it is drawn, with four spaces for a tab.
func (r diffRow) shown() string { return strings.ReplaceAll(r.text, "\t", "    ") }

// widestText is the text of the rows that takes the most room.
func widestText(rows []diffRow) string {
	widest, most := "", 0
	for _, r := range rows {
		text := r.shown()
		if columns := columnsOf([]rune(text)); columns > most {
			widest, most = text, columns
		}
	}
	return widest
}

// diffGutters are the widths of the two columns of numbers, zero for one that
// holds none.
type diffGutters struct{ before, after float32 }

// lineNumber builds the number of a line in its column, which stays empty where
// the side has no such line.
func lineNumber(n int, width float32) {
	if width == 0 {
		return
	}
	text := ""
	if n != 0 {
		text = strconv.Itoa(n)
	}
	cell(text, width, colors.muted).Style(s.FontSize(sizeCaption))
}

// reviewLine builds one row of a diff.
func reviewLine(r diffRow, numbers diffGutters, code s.Attr) {
	sign, ink, bg := "", colors.muted, s.Of()
	switch r.kind {
	case diffGap, diffNote:
		words := r.text
		if r.kind == diffGap {
			words = "···"
		}
		ui.Row().Style(s.Height(diffPitch), s.Padding(0, listPad)).Children(func() { label(words) })
		return
	case diffAdded:
		sign, ink, bg = "+", colors.ok, s.Background(colors.okSoft)
	case diffRemoved:
		sign, ink, bg = "−", colors.bad, s.Background(colors.badSoft)
	}
	ui.Row().Style(s.Height(diffPitch), s.Padding(0, listPad), bg).Children(func() {
		lineNumber(r.before, numbers.before)
		lineNumber(r.after, numbers.after)
		ui.Text(sign).Style(code, s.Width(diffSignWidth), s.TextAlign(s.Center), s.NoShrink(true), s.TextColor(ink))
		ui.Text(r.shown()).Selectable().Style(code, s.NoShrink(true), s.TextColor(colors.text))
	})
}
