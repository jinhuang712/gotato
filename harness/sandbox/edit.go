package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// editTool is the edit tool.
type editTool struct{ s *Sandbox }

// Spec describes edit.
func (t editTool) Spec() models.ToolSpec { return cloneSpec(t.s.specs[2]) }

// Execute applies every replacement to one file, or none.
func (t editTool) Execute(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return models.ToolResult{}, err
	}
	var args contract.EditArgs
	ws, failure := t.s.prepare(use, &args)
	if failure != "" {
		return failedResult(failure, nil), nil
	}
	target, failure := t.s.scoped(use.SessionID, ws, args.Path)
	if failure != "" {
		return failedResult(failure, nil), nil
	}
	raw, err := os.ReadFile(target.real)
	if errors.Is(err, fs.ErrNotExist) {
		return failedResult(fmt.Sprintf("File not found: %s. Create a file with write.", target.rel), target.meta()), nil
	}
	if err != nil {
		return failedResult(fmt.Sprintf("Cannot read %s: %v.", target.rel, err), target.meta()), nil
	}
	old := string(raw)
	updated, failure := applyEdits(old, target.rel, args.All())
	if failure != "" {
		return failedResult(failure, target.meta()), nil
	}
	if _, err := writeAtomic(target.real, []byte(updated)); err != nil {
		return failedResult(fmt.Sprintf("Cannot write %s: %v.", target.rel, err), target.meta()), nil
	}
	added, removed := lineCounts(old, updated)
	return okResult(fmt.Sprintf("Edited %s (+%d -%d)", target.rel, added, removed), target.changed(added, removed)), nil
}

// match is where one edit's old text lies in the file.
type match struct {
	edit       int // position of the edit, counted from 1
	start, end int
	newText    string
}

// applyEdits returns content with every edit applied, or the text of a
// failed result that names the edit by its position.
func applyEdits(content, name string, edits []contract.Replacement) (string, string) {
	if len(edits) == 0 {
		return "", "No replacement given. Give old_text and new_text, or edits for several."
	}
	matches := make([]match, 0, len(edits))
	for i, e := range edits {
		n := i + 1
		switch e.OldText {
		case "":
			return "", fmt.Sprintf("Edit %d: old_text is empty. Give the exact text to replace.", n)
		case e.NewText:
			return "", fmt.Sprintf("Edit %d changes nothing: old_text and new_text are the same.", n)
		}
		start, count := find(content, e.OldText)
		switch {
		case count == 0:
			return "", fmt.Sprintf("Edit %d: old_text was not found in %s. It must match the file exactly, with its whitespace and line breaks; read the file again and copy the text.", n, name)
		case count > 1:
			return "", fmt.Sprintf("Edit %d: old_text is found %d times in %s. Add surrounding lines so it is found once.", n, count, name)
		}
		matches = append(matches, match{edit: n, start: start, end: start + len(e.OldText), newText: e.NewText})
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].start < matches[j].start })
	var b strings.Builder
	at := 0
	for i, m := range matches {
		if i > 0 && m.start < matches[i-1].end {
			first, second := min(m.edit, matches[i-1].edit), max(m.edit, matches[i-1].edit)
			return "", fmt.Sprintf("Edits %d and %d overlap. Merge them into one edit.", first, second)
		}
		b.WriteString(content[at:m.start])
		b.WriteString(m.newText)
		at = m.end
	}
	b.WriteString(content[at:])
	return b.String(), ""
}

// find returns where text first occurs in content and how many times it
// occurs, overlapping occurrences counted.
func find(content, text string) (first, count int) {
	first = strings.Index(content, text)
	if first < 0 {
		return -1, 0
	}
	for at := first; at >= 0; {
		count++
		next := strings.Index(content[at+1:], text)
		if next < 0 {
			break
		}
		at += 1 + next
	}
	return first, count
}
