package rules

import (
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/harness/internal/filelock"
)

const (
	lockFileName = ".rules.lock"
	// ruleExt ends the name of a rule file.
	ruleExt = ".md"
	// tempFileMode is that of a file while it is written.
	tempFileMode = 0o600
	// maxRuleFileBytes bounds one rule file, which the model reads whole.
	maxRuleFileBytes = 256 << 10
)

var (
	// errTooLarge is why a file is not read.
	errTooLarge = invalid("exceeds %d bytes", maxRuleFileBytes)
	// errIrregular refuses a pipe or a device, and a file that another took the
	// place of while it was opened.
	errIrregular = invalid("is not a regular file")
)

// kept is a rule file as it is on disk.
type kept struct {
	content string
	mode    fs.FileMode
}

// names are the slugs of the rule files. A hidden file is that of an editor or
// of a write on its way.
func (d *openDir) names() ([]string, error) {
	entries, err := fs.ReadDir(d.root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var slugs []string
	for _, entry := range entries {
		slug, ok := strings.CutSuffix(entry.Name(), ruleExt)
		if ok && !strings.HasPrefix(entry.Name(), ".") && !entry.IsDir() {
			slugs = append(slugs, slug)
		}
	}
	return slugs, nil
}

// read reads the file of a rule, or returns ErrNotFound.
func (d *openDir) read(slug string) (kept, error) {
	f, err := d.openFile(slug+ruleExt, os.O_RDONLY)
	if errors.Is(err, fs.ErrNotExist) {
		return kept{}, ErrNotFound
	}
	if err != nil {
		return kept{}, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return kept{}, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxRuleFileBytes+1))
	if err != nil {
		return kept{}, err
	}
	if len(data) > maxRuleFileBytes {
		return kept{}, errTooLarge
	}
	return kept{content: string(data), mode: info.Mode().Perm()}, nil
}

// openFile opens a regular file in the directory.
//
// [SECURITY] a repository may hold a link in the place of the file, and swap it between the look and the opening, to have a file elsewhere read, written or locked.
func (d *openDir) openFile(name string, flag int) (*os.File, error) {
	seen, err := d.root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if err := refuseLink(seen); err != nil {
		return nil, err
	}
	// [LIVENESS] opening a pipe would wait for its other end.
	if !seen.Mode().IsRegular() {
		return nil, errIrregular
	}
	f, err := d.root.OpenFile(name, flag|oNoFollow, 0)
	if err != nil {
		if isSymlinkOpenErr(err) {
			return nil, invalid("must not be a symlink")
		}
		return nil, err
	}
	opened, err := f.Stat()
	if err == nil && !os.SameFile(seen, opened) {
		err = errIrregular
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// lock waits for the lock of the directory, which every Daemon takes to change a
// rule in it.
func (d *openDir) lock() (release func(), err error) {
	path := filepath.Join(d.path(), lockFileName)
	f, err := d.openFile(lockFileName, os.O_RDWR)
	if errors.Is(err, fs.ErrNotExist) {
		f, err = d.makeLockFile()
	}
	if err != nil {
		return nil, at(path, err)
	}
	release, err = filelock.Hold(f)
	if err != nil {
		return nil, at(path, err)
	}
	return release, nil
}

// makeLockFile makes the lock file and opens it, or opens the one that another
// made meanwhile.
//
// [CONCURRENCY] it is made alone: on macOS two openings in an os.Root that may both make a file can fail as if it were not there.
func (d *openDir) makeLockFile() (*os.File, error) {
	made, err := d.root.OpenFile(lockFileName, os.O_CREATE|os.O_EXCL|os.O_RDWR|oNoFollow, fileMode)
	if err == nil {
		return made, nil
	}
	if !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	return d.openFile(lockFileName, os.O_RDWR)
}

// change writes what edit makes of the file of a rule, and returns the rule it
// then holds. edit is given nil when there is no file.
func (d *openDir) change(slug string, want Revision, edit func(old *string) (string, error)) (Rule, error) {
	if err := ValidateSlug(slug); err != nil {
		return Rule{}, err
	}
	release, err := d.lock()
	if err != nil {
		return Rule{}, err
	}
	defer release()
	path := d.file(slug, "").Path
	now, err := d.read(slug)
	old := &now.content
	if errors.Is(err, ErrNotFound) {
		old, now.mode = nil, fileMode
	} else if err != nil {
		return Rule{}, at(path, err)
	}
	if err := want.check(old); err != nil {
		return Rule{}, err
	}
	content, err := edit(old)
	if err != nil {
		return Rule{}, err
	}
	r, err := d.file(slug, content).Rule()
	if err != nil || old != nil && content == *old {
		return r, err
	}
	if len(content) > maxRuleFileBytes {
		return Rule{}, at(path, errTooLarge)
	}
	if err := d.write(slug+ruleExt, content, now.mode); err != nil {
		return Rule{}, at(path, err)
	}
	return r, nil
}

// write replaces the file name in one rename.
func (d *openDir) write(name, content string, mode fs.FileMode) error {
	tempName := ".rule-" + rand.Text() + ".tmp"
	// [SECURITY] the temp file is the owner's alone until it is written, so nobody else reads a private rule on its way.
	temp, err := d.root.OpenFile(tempName, os.O_CREATE|os.O_EXCL|os.O_WRONLY|oNoFollow, tempFileMode)
	if err != nil {
		return err
	}
	_, err = temp.WriteString(content)
	err = errors.Join(err, temp.Chmod(mode), temp.Sync(), temp.Close())
	if err == nil {
		err = d.root.Rename(tempName, name)
	}
	if err != nil {
		return errors.Join(err, d.root.Remove(tempName))
	}
	return nil
}

// remove takes the file of a rule away. One that is too large to be read is no
// rule that a caller has seen, and goes only for AnyRevision.
func (d *openDir) remove(slug string, want Revision) error {
	if err := ValidateSlug(slug); err != nil {
		return err
	}
	release, err := d.lock()
	if err != nil {
		return err
	}
	defer release()
	path := d.file(slug, "").Path
	now, err := d.read(slug)
	switch {
	case errors.Is(err, ErrNotFound):
		if changed := want.check(nil); changed != nil {
			return changed
		}
		return ErrNotFound
	case err != nil && !errors.Is(err, errTooLarge):
		return at(path, err)
	}
	if err := want.check(&now.content); err != nil {
		return err
	}
	if err := d.root.Remove(slug + ruleExt); err != nil {
		return at(path, err)
	}
	return nil
}
