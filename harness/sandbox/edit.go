package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/tool"
	"github.com/jinhuang712/gotato/models"
)

// editTool is the edit tool.
type editTool struct{ s *Sandbox }

// Spec describes edit.
func (editTool) Spec() models.ToolSpec { return editSpec }

// Execute replaces old_text in one file, once or at every place.
func (t editTool) Execute(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return models.ToolResult{}, err
	}
	var args contract.EditArgs
	ws, failure := t.s.prepare(use, &args)
	if failure != "" {
		return tool.Failed(failure, nil), nil
	}
	f := t.s.file(use.SessionID, ws, args.Path)
	places := 0
	done, failure := f.change(func(old string, err error) (now, failure string) {
		if failure = notEditable(f, err); failure == "" {
			now, places, failure = replace(old, f.shown, args)
		}
		return now, failure
	})
	if failure != "" {
		return tool.Failed(failure, f.meta()), nil
	}
	added, removed := lineCounts(done.old, done.now)
	text := fmt.Sprintf("Edited %s (+%d -%d)", f.shown, added, removed)
	if places > 1 {
		text = fmt.Sprintf("Edited %s at %d places (+%d -%d)", f.shown, places, added, removed)
	}
	if count := len(splitLines(done.old)); mostOf(removed, count) {
		text += fmt.Sprintf("\nThis edit replaced %d of the %d lines of %s. When most of a file changes, write sends the new file once, "+
			"where edit sends the old lines and the new.", removed, count, f.shown)
	}
	return tool.OK(text, changedMeta(f, added, removed)), nil
}

// notEditable is why f cannot be edited when a read of it gave err, or "".
func notEditable(f file, err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Sprintf("File not found: %s. Create a file with write.", f.shown)
	}
	return fmt.Sprintf("Cannot read %s: %v.", f.shown, err)
}

// replace returns content with old_text replaced, once or at every place,
// and the number of places, or the text of a failed result.
func replace(content, name string, args contract.EditArgs) (updated string, places int, failure string) {
	switch args.OldText {
	case "":
		return "", 0, "old_text is empty. Give the exact text to replace."
	case args.NewText:
		return "", 0, "This edit changes nothing: old_text and new_text are the same."
	}
	oldMatch, newMatch, places := matchEdit(content, args.OldText, args.NewText)
	switch {
	case places == 0:
		return "", 0, fmt.Sprintf("old_text was not found in %s. It must match the file exactly, with its whitespace and line breaks; read the file again and copy the text.", name)
	case places > 1 && !args.ReplaceAll:
		return "", 0, fmt.Sprintf("old_text is found %d times in %s. Add surrounding lines so it is found once, or set replace_all to replace every one.", places, name)
	}
	return strings.ReplaceAll(content, oldMatch, newMatch), places, ""
}

// matchEdit finds exact occurrences of oldText in content, falling back to
// matching LF oldText against CRLF content while preserving CRLF line endings
// in newText without rewriting unrelated lines or doubling CR before leading LF.
func matchEdit(content, oldText, newText string) (oldMatch, newMatch string, places int) {
	if n := strings.Count(content, oldText); n > 0 {
		// Only expand LF in newText when oldText is a single-line match; a
		// multi-line exact match may start after '\r' or intentionally change EOLs.
		if !strings.Contains(oldText, "\n") && isPureCRLF(content) && !strings.Contains(newText, "\r\n") {
			newText = strings.ReplaceAll(newText, "\n", "\r\n")
		}
		return oldText, newText, n
	}
	if !strings.Contains(content, "\r\n") || !strings.Contains(oldText, "\n") || strings.Contains(oldText, "\r\n") {
		return oldText, newText, 0
	}
	crlfOld := strings.ReplaceAll(oldText, "\n", "\r\n")
	n := strings.Count(content, crlfOld)
	if n == 0 {
		return oldText, newText, 0
	}
	crlfNew := newText
	if !strings.Contains(crlfNew, "\r\n") {
		crlfNew = strings.ReplaceAll(crlfNew, "\n", "\r\n")
	}
	return crlfOld, crlfNew, n
}

func isPureCRLF(s string) bool {
	crlf := strings.Count(s, "\r\n")
	return crlf > 0 && crlf == strings.Count(s, "\n")
}
