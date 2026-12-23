package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strconv"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/tool"
	"github.com/jinhuang712/gotato/models"
)

// writeTool is the write tool.
type writeTool struct{ s *Sandbox }

// Spec describes write.
func (writeTool) Spec() models.ToolSpec { return writeSpec }

// Execute creates or replaces one file, or adds to its end.
func (t writeTool) Execute(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return models.ToolResult{}, err
	}
	var args contract.WriteArgs
	ws, failure := t.s.prepare(use, &args)
	if failure != "" {
		return tool.Failed(failure, nil), nil
	}
	f := t.s.file(use.SessionID, ws, args.Path)
	if f.scratch != "" {
		if _, err := t.s.MakeScratchpad(use.SessionID); err != nil {
			return tool.Failed(fmt.Sprintf("Cannot create the Scratchpad: %v.", err), f.meta()), nil
		}
	}
	old, err := f.read()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return tool.Failed(fmt.Sprintf("Cannot write %s: %v.", f.shown, err), f.meta()), nil
	}
	content := args.Content
	if args.Append {
		content = string(old) + args.Content
	}
	created, err := f.replace([]byte(content))
	if err != nil {
		return tool.Failed(fmt.Sprintf("Cannot write %s: %v.", f.shown, err), f.meta()), nil
	}
	added, removed := lineCounts(string(old), content)
	meta := changedMeta(f, added, removed)
	if created {
		meta[contract.MetaCreated] = "true"
	}
	return tool.OK(writeText(f.shown, args, len(splitLines(string(old))), added, removed), meta), nil
}

// writeText is the text of a write's result: what it did and its counts, and
// a note when a write kept most of the old lines and added no more than it kept.
// A write that kept just half is told nothing, and neither is such an edit.
func writeText(rel string, args contract.WriteArgs, lines, added, removed int) string {
	if args.Append {
		return fmt.Sprintf("Appended to %s (+%d -%d)", rel, added, removed)
	}
	text := fmt.Sprintf("Wrote %s (+%d -%d)", rel, added, removed)
	kept := lines - removed
	if mostOf(kept, lines) && kept >= added {
		text += fmt.Sprintf("\nThis write kept %d of the %d lines of %s. When most of a file stays, edit sends only the lines that change.", kept, lines, rel)
	}
	return text
}

// changedMeta is the metadata of f with the counts of a change to it.
func changedMeta(f file, added, removed int) map[string]string {
	meta := f.meta()
	meta[contract.MetaAdded] = strconv.Itoa(added)
	meta[contract.MetaRemoved] = strconv.Itoa(removed)
	return meta
}
