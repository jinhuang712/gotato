package window

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

const (
	diffPitch       = 22
	diffNumberWidth = 39
	diffSignWidth   = 22
	noRecordedText  = "No recorded diff for this change"
)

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

func sessionDiff(edits []timeline.FileEdit) []diffRow {
	if len(edits) == 0 {
		return []diffRow{{kind: diffGap, text: noRecordedText}}
	}
	var rows []diffRow
	for i, edit := range edits {
		title := editTitle(edit)
		if len(edits) > 1 {
			title = fmt.Sprintf("%d  ·  %s", i+1, title)
		}
		rows = append(rows, diffRow{kind: diffGap, text: title})
		if edit.Kind == timeline.FileEditUnknown {
			continue
		}
		rows = append(rows, editRows(edit)...)
	}
	return rows
}

func editRows(edit timeline.FileEdit) []diffRow {
	change := reviewDiff(edit.Before, edit.After, nil)
	// An edit may start halfway through a line. Its positions aren't file coordinates.
	if edit.Kind == timeline.FileEditReplace || edit.Kind == timeline.FileEditAppend {
		for j := range change {
			change[j].old, change[j].new = 0, 0
		}
	}
	return change
}

func reviewDiff(before, after string, err error) []diffRow {
	var rows []diffRow
	if err == nil {
		rows, err = lineDiff(before, after)
	}
	if len(rows) > 0 {
		return rows
	}
	msg := "No local HEAD comparison available"
	switch {
	case err == nil:
		msg = "No text changes"
	case errors.Is(err, errDiffLarge):
		msg = "Change too large to preview"
	case errors.Is(err, errDiffBinary):
		msg = "Preview requires UTF-8 text"
	}
	return []diffRow{{kind: diffGap, text: msg}}
}

// reviewLines builds the rows of a diff. The gutters are as wide as the whole file
// needs, and the list scrolls sideways as far as its widest line.
func (v *filesView) reviewLines(rows []diffRow) {
	at := make([]int, len(rows))
	var numbers diffGutters
	for i, r := range rows {
		at[i] = i
		if r.old != 0 {
			numbers.old = diffNumberWidth
		}
		if r.new != 0 {
			numbers.new = diffNumberWidth
		}
		rows[i].text = strings.ReplaceAll(r.text, "\t", "    ")
	}
	code := s.Of(s.Font("monospace"), s.FontSize(sizeCode), s.SingleLine(true))
	width := ui.ShapeText(widestText(rows), code, 0).Width + numbers.old + numbers.new + diffSignWidth + 2*listPad
	list := ui.List(at, func(i int) int { return i }, func(i int, _ ui.ListRow) {
		v.reviewLine(rows[i], numbers, code)
	})
	list.RowHeight(diffPitch).RowWidth(width).RowStyle(s.Width(s.Fill))
	list.Style(s.Grow(1), s.MinHeight(0), s.Radius(radiusControl))
}

// widestText is the text of the rows that takes the most room.
func widestText(rows []diffRow) string {
	widest, most := "", 0
	for _, r := range rows {
		if columns := columnsOf([]rune(r.text)); columns > most {
			widest, most = r.text, columns
		}
	}
	return widest
}

type diffGutters struct{ old, new float32 }

func (v *filesView) lineNumber(n int, width float32) {
	if width == 0 {
		return
	}
	text := ""
	if n != 0 {
		text = strconv.Itoa(n)
	}
	v.a.cell(text, width, v.a.look.muted).Style(s.FontSize(sizeCaption))
}

func (v *filesView) reviewLine(r diffRow, numbers diffGutters, code s.Attr) {
	a := v.a
	sign, ink, bg := "", a.look.muted, s.Of()
	switch r.kind {
	case diffGap:
		label := r.text
		if label == "" {
			label = "···"
		}
		ui.Row().Style(s.Height(diffPitch), s.Padding(0, listPad)).Children(func() { a.label(label) })
		return
	case diffAdded:
		sign, ink, bg = "+", a.look.ok, s.Background(a.look.okSoft)
	case diffRemoved:
		sign, ink, bg = "−", a.look.bad, s.Background(a.look.badSoft)
	}
	ui.Row().Style(s.Height(diffPitch), s.Padding(0, listPad), bg).Children(func() {
		v.lineNumber(r.old, numbers.old)
		v.lineNumber(r.new, numbers.new)
		ui.Text(sign).Style(code, s.Width(diffSignWidth), s.TextAlign(s.Center), s.NoShrink(true), s.TextColor(ink))
		ui.Text(r.text).Selectable().Style(code, s.NoShrink(true), s.TextColor(a.look.text))
	})
}
