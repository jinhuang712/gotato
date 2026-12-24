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
	"github.com/jinhuang712/gotato/harness/internal/folder"
	"github.com/jinhuang712/gotato/harness/internal/keylock"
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
	// errReadOnly and errChanged are why a file is not changed.
	errReadOnly = errors.New("it is read-only")
	errChanged  = errors.New("the file changed meanwhile; read it again")
)

// tooLargeError is why a file is not held in memory whole. bytes is what it
// has, or 0 when it only turned out to have more than maxFileBytes.
type tooLargeError struct{ bytes int64 }

func (e tooLargeError) Error() string {
	if e.bytes == 0 {
		return fmt.Sprintf("it is more than the %d bytes a tool holds", maxFileBytes)
	}
	return fmt.Sprintf("it is %d bytes, more than the %d a tool holds", e.bytes, maxFileBytes)
}

// file is a file a call names. Every tool opens and changes it through its
// methods, which follow a link at its path to the same place.
type file struct {
	// path is absolute and cleaned, as the model named it.
	path string
	// real is where path leads, also when no file is there yet: the one name
	// the file has for everyone but the model. lost is why path leads nowhere,
	// or nil.
	real string
	lost error
	// shown is how a result names it: relative to the workspace, or to the
	// Scratchpad after its variable, or path itself.
	shown string
	// scratch is the Scratchpad when the file lies in it, or "".
	scratch string
	// kept is set for a file of the Daemon's, which is not of the person's work.
	kept bool
	// changing holds the files that a call changes now, for all Sessions.
	changing *keylock.Locks
}

// file is the file that path names in a call of session, whose workspace is ws.
func (s *Sandbox) file(session models.SessionID, ws, path string) file {
	f := file{path: s.resolvePath(session, ws, path), changing: &s.changing}
	f.real, f.lost = placeOf(f.path)
	f.kept = s.work.leavesOut(f.real, func() []string { return s.work.folders(ws) })
	f.shown = f.path
	if scratch, err := s.scratchpad(session); err == nil {
		if rel, ok := below(scratch, f.path); ok {
			f.shown, f.scratch = "$"+contract.ScratchpadEnv+"/"+filepath.ToSlash(rel), scratch
			return f
		}
	}
	if rel, ok := below(ws, f.path); ok {
		f.shown = rel
	}
	return f
}

// placeOf is the real path of the file that a write to path makes or changes,
// and path itself with the reason when it leads nowhere, such as a link to
// itself.
func placeOf(path string) (string, error) {
	end, err := atomicfile.Resolve(path)
	if err != nil {
		return path, err
	}
	// The folders on the way may be links too while the file is not there yet.
	return folder.Real(end), nil
}

// meta is the metadata every result about f carries. A file that the Daemon
// keeps is marked, so a Client does not count it to the person's work.
func (f file) meta() map[string]string {
	meta := map[string]string{contract.MetaPath: f.real}
	if f.kept {
		meta[contract.MetaScratchpad] = "true"
	}
	return meta
}

// open opens the file at path, or says what is there instead. The info is that
// of the file it opened.
func open(path string) (*os.File, fs.FileInfo, error) {
	info, err := os.Stat(path)
	if err == nil {
		err = regular(info)
	}
	if err != nil {
		// [LIVENESS] opening a pipe waits for someone to write to it.
		return nil, nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	if info, err = f.Stat(); err == nil {
		err = regular(info)
	}
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

// regular is why info is not that of a file, or nil.
func regular(info fs.FileInfo) error {
	switch {
	case info.IsDir():
		return errFolder
	case !info.Mode().IsRegular():
		return errSpecial
	}
	return nil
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

// change is what a call made of a file: the text it held and the one it holds,
// and whether the call created it.
type change struct {
	old, now string
	created  bool
	// unread is set when the call replaced a file whose text nobody read, so
	// old says nothing.
	unread bool
}

// change makes what edit returns the whole of the file, creating it and its
// folder when they are missing and keeping the mode of a file that is there, or
// returns why nothing changed. It is the only way a tool changes a file. edit is
// given what the file holds, or why that cannot be read, which is fs.ErrNotExist
// when it is not there yet and a tooLargeError when it is too large to hold. It
// returns a failure for an err it cannot go on from.
//
// [DATA-LOSS] the Sessions of a Daemon work on the same files, so one waits until the change of another is made.
func (f file) change(edit func(old string, err error) (now, failure string)) (change, string) {
	old, seen, err := []byte(nil), fs.FileInfo(nil), f.lost
	if err == nil {
		defer f.changing.Lock(f.real)()
		old, seen, err = readWhole(f.real)
	}
	done := change{old: string(old), created: seen == nil, unread: seen != nil && err != nil}
	var failure string
	if done.now, failure = edit(done.old, err); failure != "" {
		return change{}, failure
	}
	if err := replaceSeen(f.real, []byte(done.now), seen); err != nil {
		return change{}, fmt.Sprintf("Cannot write %s: %v.", f.shown, err)
	}
	return done, ""
}

// readWhole returns what the file at path holds, and the file as it was when the
// read began, which it returns with a tooLargeError too.
func readWhole(path string) ([]byte, fs.FileInfo, error) {
	f, info, err := open(path)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()
	// [LIVENESS] a file of any size would take the memory every Session shares.
	if info.Size() > maxFileBytes {
		return nil, info, tooLargeError{bytes: info.Size()}
	}
	// A file may grow, and one of the system may state no size at all.
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	switch {
	case err != nil:
		return nil, nil, err
	case len(data) > maxFileBytes:
		return nil, info, tooLargeError{}
	}
	return data, info, nil
}

// replaceSeen replaces the file at path, which a read found as seen, nil for
// none, unless it is another by now.
func replaceSeen(path string, content []byte, seen fs.FileInfo) error {
	mode := os.FileMode(fileMode)
	if seen != nil {
		mode = seen.Mode().Perm()
		if err := writable(path); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return fmt.Errorf("create the directory: %w", err)
	}
	// [LIMITATION] no system replaces a file only if it is still the same, so a change that falls between this look and the rename is lost.
	return atomicfile.WriteIf(path, content, mode, func() error { return stillThere(path, seen) })
}

// writable refuses a file that may not be written to. A rename asks for no more
// than a right on the folder, and would replace it all the same.
func writable(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	switch {
	case err == nil:
		return f.Close()
	case errors.Is(err, fs.ErrPermission):
		return errReadOnly
	}
	// Any other reason, such as that the file is a program that runs, does not keep a rename from taking its place.
	return nil
}

// stillThere returns errChanged when the file at path is not as it was seen, nil
// for none.
func stillThere(path string, seen fs.FileInfo) error {
	now, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		now, err = nil, nil
	}
	if err != nil {
		return err
	}
	if now == nil && seen == nil {
		return nil
	}
	// [DATA-LOSS] a person or a command may have changed the file since it was read, and its new text would be replaced unseen.
	if now == nil || seen == nil || !os.SameFile(now, seen) || now.Size() != seen.Size() || !now.ModTime().Equal(seen.ModTime()) {
		return errChanged
	}
	return nil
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
func (s *Sandbox) describeUnreadable(path string, err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return s.withShell("File not found: "+path+". Check the path", ", or look for the file with bash (ls, fd, find)") + "."
	case errors.Is(err, errFolder):
		return s.withShell(path+" is a directory.", " List it with bash, for example: ls -la "+path)
	}
	return fmt.Sprintf("Cannot read %s: %v.", path, err)
}
