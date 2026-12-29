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
// in newText without rewriting unrelated lines or splitting CRLF boundaries.
func matchEdit(content, oldText, newText string) (oldMatch, newMatch string, places int) {
	exact := strings.Count(content, oldText)
	if oldM, newM, n, ok := matchLeadingLFInCRLF(content, oldText, newText, exact); ok {
		return oldM, newM, n
	}
	if exact > 0 {
		if !strings.Contains(oldText, "\n") && isPureCRLF(content) {
			newText = normalizeNewCRLF(newText)
		}
		return oldText, newText, exact
	}
	return matchCRLFEdit(content, oldText, newText)
}

func matchLeadingLFInCRLF(content, oldText, newText string, exact int) (oldMatch, newMatch string, places int, ok bool) {
	if exact == 0 || !allExactMatchesSplitCRLF(content, oldText) {
		return "", "", 0, false
	}
	// Every exact occurrence sits immediately after '\r', so expanding only the
	// leading boundary to "\r"+oldText targets the exact same spans without
	// jumping to a different CRLF block in mixed-ending files.
	expanded := "\r" + oldText
	switch {
	case isPureCRLF(content):
		newText = normalizeNewCRLF(newText)
	case strings.HasPrefix(newText, "\n") && !strings.HasPrefix(newText, "\r\n"):
		newText = "\r" + newText
	}
	return expanded, newText, exact, true
}

// allExactMatchesSplitCRLF reports whether oldText starts with LF and every
// exact occurrence in content sits immediately after '\r', so replacing it
// literally would split a CRLF pair.
func allExactMatchesSplitCRLF(content, oldText string) bool {
	if !strings.HasPrefix(oldText, "\n") || strings.Contains(oldText, "\r\n") {
		return false
	}
	found := false
	for off := 0; off < len(content); {
		idx := strings.Index(content[off:], oldText)
		if idx < 0 {
			break
		}
		pos := off + idx
		found = true
		if pos == 0 || content[pos-1] != '\r' {
			return false
		}
		off = pos + len(oldText)
	}
	return found
}

func matchCRLFEdit(content, oldText, newText string) (oldMatch, newMatch string, places int) {
	if !strings.Contains(content, "\r\n") || !strings.Contains(oldText, "\n") || strings.Contains(oldText, "\r\n") {
		return oldText, newText, 0
	}
	crlfOld := strings.ReplaceAll(oldText, "\n", "\r\n")
	n := strings.Count(content, crlfOld)
	if n == 0 {
		return oldText, newText, 0
	}
	return crlfOld, normalizeNewCRLF(newText), n
}

func normalizeNewCRLF(newText string) string {
	if strings.Contains(newText, "\r\n") {
		return newText
	}
	return strings.ReplaceAll(newText, "\n", "\r\n")
}

func isPureCRLF(s string) bool {
	crlf := strings.Count(s, "\r\n")
	return crlf > 0 && crlf == strings.Count(s, "\n")
}
