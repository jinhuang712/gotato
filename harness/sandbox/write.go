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
	done, failure := f.change(func(old string, err error) (now, failure string) { return written(f, args, old, err) })
	if failure != "" {
		return tool.Failed(failure, f.meta()), nil
	}
	if done.unread {
		return tool.OK("Wrote "+f.shown, f.meta()), nil
	}
	added, removed := lineCounts(done.old, done.now)
	meta := changedMeta(f, added, removed)
	if done.created {
		meta[contract.MetaCreated] = "true"
	}
	return tool.OK(writeText(f.shown, args, len(splitLines(done.old)), added, removed), meta), nil
}

// written is what f holds after the call args, when a read of it gave old and
// err, or why it cannot be written.
func written(f file, args contract.WriteArgs, old string, err error) (now, failure string) {
	// What does not append needs the old text for the counts of its lines alone.
	_, tooLarge := errors.AsType[tooLargeError](err)
	switch {
	case err != nil && !errors.Is(err, fs.ErrNotExist) && (args.Append || !tooLarge):
		return "", fmt.Sprintf("Cannot write %s: %v.", f.shown, err)
	case args.Append:
		return old + args.Content, ""
	}
	return args.Content, ""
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
