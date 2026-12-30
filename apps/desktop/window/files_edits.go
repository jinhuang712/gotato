package window

import (
	"context"
	"errors"
	"fmt"

	"github.com/jinhuang712/gotato/harness/timeline"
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
