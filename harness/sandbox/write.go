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

// Execute creates or replaces one file inside the workspace.
func (t writeTool) Execute(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return models.ToolResult{}, err
	}
	var args contract.WriteArgs
	ws, failure := t.s.prepare(use, &args)
	if failure != "" {
		return failedResult(failure, nil), nil
	}
	target, failure := t.s.scoped(use.SessionID, ws, args.Path)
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
	created, err := writeAtomic(target.real, []byte(args.Content))
	if err != nil {
		return failedResult(fmt.Sprintf("Cannot write %s: %v.", target.rel, err), target.meta()), nil
	}
	added, removed := lineCounts(string(old), args.Content)
	meta := target.changed(added, removed)
	if created {
		meta[contract.MetaCreated] = "true"
	}
	return okResult(fmt.Sprintf("Wrote %s (+%d -%d)", target.rel, added, removed), meta), nil
}

// target is a path a write or an edit changes.
type target struct {
	path    string // absolute and cleaned, as the model named it
	real    string // the file that is written, with symbolic links resolved
	rel     string // path relative to the workspace, or to the Scratchpad after its variable
	scratch string // the Scratchpad when the path lies inside it, empty otherwise
}

// meta is the metadata every result about t carries.
func (t target) meta() map[string]string {
	return map[string]string{contract.MetaPath: t.path}
}

// changed is meta with the counts of a change.
func (t target) changed(added, removed int) map[string]string {
	meta := t.meta()
	meta[contract.MetaAdded] = strconv.Itoa(added)
	meta[contract.MetaRemoved] = strconv.Itoa(removed)
	return meta
}

// inside returns where real lies relative to dir, and whether it lies in dir
// itself or below it, neither dir nor a path outside it.
func inside(dir, real string) (string, bool) {
	rel, err := filepath.Rel(dir, real)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// scoped resolves path against ws and returns it when, with symbolic links
// resolved, it lies inside ws or inside the Scratchpad of session. A
// non-empty failure is the text of a failed result.
func (s *Sandbox) scoped(session models.SessionID, ws, path string) (target, string) {
	t := target{path: resolve(ws, s.expand(session, path))}
	scratch, scratchErr := s.scratchpad(session)
	outside := fmt.Sprintf("%s is outside the workspace %s and your Scratchpad $%s. Use a path inside one of them.", path, ws, contract.ScratchpadEnv)
	realWS, err := filepath.EvalSymlinks(ws)
	if err != nil {
		return t, fmt.Sprintf("Cannot use the workspace %s: %v.", ws, err)
	}
	real, err := resolveExisting(t.path)
	if err != nil {
		return t, fmt.Sprintf("Cannot resolve %s: %v.", path, err)
	}
	// [SECURITY] a path outside the workspace and the Session's own Scratchpad, or one that leaves them through a symbolic link, is never written.
	if rel, ok := inside(realWS, real); ok {
		t.real = real
		if t.rel, err = filepath.Rel(ws, t.path); err != nil || strings.HasPrefix(t.rel, "..") {
			t.rel = rel
		}
		return t, ""
	}
	if scratchErr != nil {
		return t, outside
	}
	realScratch, err := resolveExisting(scratch)
	if err != nil {
		return t, fmt.Sprintf("Cannot use the Scratchpad: %v.", err)
	}
	rel, ok := inside(realScratch, real)
	if !ok {
		return t, outside
	}
	t.real, t.scratch = real, scratch
	t.rel = "$" + contract.ScratchpadEnv + "/" + filepath.ToSlash(rel)
	return t, ""
}

// resolveExisting resolves the symbolic links of path's nearest existing
// part, path itself included, and joins the rest to it.
func resolveExisting(path string) (string, error) {
	rest := ""
	for current := path; ; {
		real, err := filepath.EvalSymlinks(current)
		if err == nil {
			return filepath.Join(real, rest), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(current)
		// [LIVENESS] the walk ends at the root, which always exists.
		if parent == current {
			return "", err
		}
		rest = filepath.Join(filepath.Base(current), rest)
		current = parent
	}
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
