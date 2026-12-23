package sandbox

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/atomicfile"
	"github.com/jinhuang712/gotato/models"
)

const (
	// maxFileBytes is the largest file a tool holds in memory whole: as much as
	// a command's saved output, so what a command left can be edited.
	maxFileBytes = maxSavedOutputBytes
	// fileMode is the mode of a file a write creates.
	fileMode = 0o644
)

var (
	errFolder  = errors.New("it is a directory")
	errSpecial = errors.New("it is a pipe or a device, not a file")
)

// file is a file a call names. Every tool opens and replaces it through its
// methods, which follow a link at its path to the same place.
type file struct {
	// path is absolute and cleaned, as the model named it.
	path string
	// shown is how a result names it: relative to the workspace, or to the
	// Scratchpad after its variable, or path itself.
	shown string
	// scratch is the Scratchpad when the file lies in it, or "".
	scratch string
}

// file is the file that path names in a call of session, whose workspace is ws.
func (s *Sandbox) file(session models.SessionID, ws, path string) file {
	path = s.resolvePath(session, ws, path)
	if scratch, err := s.scratchpad(session); err == nil {
		if rel, ok := below(scratch, path); ok {
			return file{path: path, shown: "$" + contract.ScratchpadEnv + "/" + filepath.ToSlash(rel), scratch: scratch}
		}
	}
	if rel, ok := below(ws, path); ok {
		return file{path: path, shown: rel}
	}
	return file{path: path, shown: path}
}

// meta is the metadata every result about f carries. A file of the Scratchpad
// is marked, so a Client does not count it to the person's work.
func (f file) meta() map[string]string {
	meta := map[string]string{contract.MetaPath: f.path}
	if f.scratch != "" {
		meta[contract.MetaScratchpad] = "true"
	}
	return meta
}

// open opens the file at path, or says what is there instead.
func open(path string) (*os.File, fs.FileInfo, error) {
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return nil, nil, err
	case info.IsDir():
		return nil, info, errFolder
	case !info.Mode().IsRegular():
		// [LIVENESS] opening a pipe waits for someone to write to it.
		return nil, info, errSpecial
	}
	f, err := os.Open(path)
	return f, info, err
}

// readHead returns the first n bytes of the file at path, or all of a shorter
// one.
func readHead(path string, n int64) ([]byte, error) {
	f, _, err := open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, n))
}

// read returns the whole file.
func (f file) read() ([]byte, error) {
	opened, info, err := open(f.path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = opened.Close() }()
	// [LIVENESS] a file of any size would take the memory every Session shares.
	if info.Size() > maxFileBytes {
		return nil, fmt.Errorf("it is %d bytes, more than the %d a tool holds", info.Size(), maxFileBytes)
	}
	return io.ReadAll(opened)
}

// replace makes content the whole of the file, creating it and its folder when
// they are missing and keeping the mode of a file that is there, and reports
// whether it created the file.
func (f file) replace(content []byte) (created bool, err error) {
	path, err := atomicfile.Resolve(f.path)
	if err != nil {
		return false, err
	}
	mode := os.FileMode(fileMode)
	info, err := os.Stat(path)
	switch {
	case err == nil:
		mode = info.Mode().Perm()
	case errors.Is(err, fs.ErrNotExist):
		created = true
	default:
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return false, fmt.Errorf("create the directory: %w", err)
	}
	return created, atomicfile.Write(path, content, mode)
}

// below returns where path lies relative to dir, and whether it lies below dir:
// neither dir itself nor a path outside it.
func below(dir, path string) (string, bool) {
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return "", false
	}
	return rel, true
}

// describeUnreadable says why read or view cannot use the file at path, with
// the way that is left when the model has a shell.
func describeUnreadable(path string, err error, mode shellMode) string {
	switch {
	case errors.Is(err, fs.ErrNotExist) && mode == shellDisabled:
		return fmt.Sprintf("File not found: %s. Check the path.", path)
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Sprintf("File not found: %s. Check the path, or look for the file with bash (ls, fd, find).", path)
	case errors.Is(err, errFolder) && mode == shellDisabled:
		return fmt.Sprintf("%s is a directory, not a file.", path)
	case errors.Is(err, errFolder):
		return fmt.Sprintf("%s is a directory. List it with bash, for example: ls -la %s", path, path)
	}
	return fmt.Sprintf("Cannot read %s: %v.", path, err)
}
