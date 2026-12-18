package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// fileMode is the mode of a file a write creates.
const fileMode = 0o644

// writeTool is the write tool.
type writeTool struct{ s *Sandbox }

// Spec describes write.
func (t writeTool) Spec() models.ToolSpec { return cloneSpec(t.s.specs[1]) }

// Execute creates or replaces one file, or adds to its end.
func (t writeTool) Execute(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return models.ToolResult{}, err
	}
	var args contract.WriteArgs
	ws, failure := t.s.prepare(use, &args)
	if failure != "" {
		return failedResult(failure, nil), nil
	}
	target, failure := t.s.locate(use.SessionID, ws, args.Path)
	if failure != "" {
		return failedResult(failure, nil), nil
	}
	if target.scratch != "" {
		if err := os.MkdirAll(target.scratch, scratchMode); err != nil {
			return failedResult(fmt.Sprintf("Cannot create the Scratchpad: %v.", err), target.meta()), nil
		}
	}
	old, err := os.ReadFile(target.real)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return failedResult(fmt.Sprintf("Cannot write %s: %v.", target.rel, err), target.meta()), nil
	}
	content := args.Content
	if args.Append {
		content = string(old) + args.Content
	}
	created, err := writeAtomic(target.real, []byte(content))
	if err != nil {
		return failedResult(fmt.Sprintf("Cannot write %s: %v.", target.rel, err), target.meta()), nil
	}
	added, removed := lineCounts(string(old), content)
	meta := target.changed(added, removed)
	if created {
		meta[contract.MetaCreated] = "true"
	}
	return okResult(writeText(target.rel, args, len(splitLines(string(old))), added, removed), meta), nil
}

// writeText is the text of a write's result: what it did and its counts, and
// a note when a write kept most of the old lines and added no more than it kept.
func writeText(rel string, args contract.WriteArgs, lines, added, removed int) string {
	if args.Append {
		return fmt.Sprintf("Appended to %s (+%d -%d)", rel, added, removed)
	}
	text := fmt.Sprintf("Wrote %s (+%d -%d)", rel, added, removed)
	kept := lines - removed
	if 2*removed < lines && kept >= added {
		text += fmt.Sprintf("\nThis write kept %d of the %d lines of %s. When most of a file stays, edit sends only the lines that change.", kept, lines, rel)
	}
	return text
}

// target is a path a write or an edit changes.
type target struct {
	path    string // absolute and cleaned, as the model named it
	real    string // the file that is written, with a link at its end followed
	rel     string // path relative to the workspace, or to the Scratchpad after its variable, or path itself
	scratch string // the Scratchpad when the path lies inside it, empty otherwise
}

// meta is the metadata every result about t carries.
func (t target) meta() map[string]string {
	meta := map[string]string{contract.MetaPath: t.path}
	if t.scratch != "" {
		meta[contract.MetaScratchpad] = "true"
	}
	return meta
}

// changed is meta with the counts of a change.
func (t target) changed(added, removed int) map[string]string {
	meta := t.meta()
	meta[contract.MetaAdded] = strconv.Itoa(added)
	meta[contract.MetaRemoved] = strconv.Itoa(removed)
	return meta
}

// inside returns where path lies relative to dir, and whether it lies below
// dir, neither dir itself nor a path outside it.
func inside(dir, path string) (string, bool) {
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// locate resolves path as read does and names the file a write or an edit
// changes. A non-empty failure is the text of a failed result.
func (s *Sandbox) locate(session models.SessionID, ws, path string) (target, string) {
	t := target{path: s.resolvePath(session, ws, path)}
	t.rel = t.path
	if scratch, rel := s.scratchPath(session, t.path); scratch != "" {
		t.scratch = scratch
		t.rel = "$" + contract.ScratchpadEnv + "/" + filepath.ToSlash(rel)
	} else if rel, ok := inside(ws, t.path); ok {
		t.rel = rel
	}
	// A file that is a symbolic link is written through, so the link stays.
	t.real = t.path
	real, err := filepath.EvalSymlinks(t.path)
	switch {
	case err == nil:
		t.real = real
	case !errors.Is(err, fs.ErrNotExist):
		return t, fmt.Sprintf("Cannot resolve %s: %v.", t.rel, err)
	}
	return t, ""
}

// writeAtomic writes content to path through a temporary file in the same
// directory and a rename, keeping the mode of a file that exists, and reports
// whether it created the file.
func writeAtomic(path string, content []byte) (created bool, err error) {
	mode := os.FileMode(fileMode)
	info, err := os.Stat(path)
	switch {
	case err == nil && info.IsDir():
		return false, errors.New("it is a directory")
	case err == nil:
		mode = info.Mode().Perm()
	case errors.Is(err, fs.ErrNotExist):
		created = true
	default:
		return false, err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return false, fmt.Errorf("create the directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return false, fmt.Errorf("create a temporary file: %w", err)
	}
	// [DATA-LOSS] a failed write leaves the old file whole and no temporary file behind.
	if err := fillTemp(tmp, content, mode); err != nil {
		_ = os.Remove(tmp.Name())
		return false, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return false, fmt.Errorf("replace the file: %w", err)
	}
	return created, nil
}

// fillTemp writes content to tmp, sets its mode and closes it.
func fillTemp(tmp *os.File, content []byte, mode os.FileMode) error {
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write the temporary file: %w", err)
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set the mode: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close the temporary file: %w", err)
	}
	return nil
}
