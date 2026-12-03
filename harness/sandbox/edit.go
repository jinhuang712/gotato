package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// editTool is the edit tool.
type editTool struct{ s *Sandbox }

// Spec describes edit.
func (t editTool) Spec() models.ToolSpec { return cloneSpec(t.s.specs[2]) }

// Execute replaces old_text in one file, once or at every place.
func (t editTool) Execute(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return models.ToolResult{}, err
	}
	var args contract.EditArgs
	ws, failure := t.s.prepare(use, &args)
	if failure != "" {
		return failedResult(failure, nil), nil
	}
	target, failure := t.s.locate(use.SessionID, ws, args.Path)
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
	updated, places, failure := replace(old, target.rel, args)
	if failure != "" {
		return failedResult(failure, target.meta()), nil
	}
	if _, err := writeAtomic(target.real, []byte(updated)); err != nil {
		return failedResult(fmt.Sprintf("Cannot write %s: %v.", target.rel, err), target.meta()), nil
	}
	added, removed := lineCounts(old, updated)
	text := fmt.Sprintf("Edited %s (+%d -%d)", target.rel, added, removed)
	if places > 1 {
		text = fmt.Sprintf("Edited %s at %d places (+%d -%d)", target.rel, places, added, removed)
	}
	if lines := len(splitLines(old)); 2*removed > lines {
		text += fmt.Sprintf("\nThis edit replaced %d of the %d lines of %s. When most of a file changes, write sends the new file once, where edit sends the old lines and the new.", removed, lines, target.rel)
	}
	return okResult(text, target.changed(added, removed)), nil
}

// replace returns content with old_text replaced, once or at every place,
// and the number of places, or the text of a failed result.
func replace(content, name string, args contract.EditArgs) (string, int, string) {
	switch args.OldText {
	case "":
		return "", 0, "old_text is empty. Give the exact text to replace."
	case args.NewText:
		return "", 0, "This edit changes nothing: old_text and new_text are the same."
	}
	places := strings.Count(content, args.OldText)
	switch {
	case places == 0:
		return "", 0, fmt.Sprintf("old_text was not found in %s. It must match the file exactly, with its whitespace and line breaks; read the file again and copy the text.", name)
	case places > 1 && !args.ReplaceAll:
		return "", 0, fmt.Sprintf("old_text is found %d times in %s. Add surrounding lines so it is found once, or set replace_all to replace every one.", places, name)
	}
	return strings.ReplaceAll(content, args.OldText, args.NewText), places, ""
}
