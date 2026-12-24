package settingsfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jinhuang712/gotato/harness/internal/problem"
)

// File is one file of settings in the person's configuration directory.
// The zero File is that of a person with no such directory: it reads as empty
// and refuses every change.
type File struct{ path, lock string }

// In is the file of a name in the configuration directory dir, or the zero
// File when dir is empty. The name may be a path below dir, whose files are all
// changed one at a time.
func In(dir, name string) File {
	if dir == "" {
		return File{}
	}
	if whole, err := filepath.Abs(dir); err == nil {
		dir = whole
	}
	return File{path: filepath.Join(dir, name), lock: filepath.Join(dir, lockName)}
}

// Path is where the file is, or "" for the zero File.
func (f File) Path() string { return f.path }

// Read is what a file of JSON holds, nothing when it is not there. An error is
// worded for the person: it names the file, and has no code. The file and what is
// wrong with it are apart in it, as a problem.FileError.
func (f File) Read() (*Document, error) {
	text, err := f.Text()
	if err != nil {
		return nil, err
	}
	return f.parse(text)
}

// Text is the text of the file, none when it is not there.
func (f File) Text() ([]byte, error) {
	if f.path == "" {
		return nil, nil
	}
	text, err := os.ReadFile(f.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read %s: %w", f.path, problem.FileError{Path: f.path, Err: err})
	}
	return text, nil
}

// parse is text as a Document, or an error that names the file.
func (f File) parse(text []byte) (*Document, error) {
	doc, err := parse(text)
	if err != nil {
		return nil, fmt.Errorf("%s %w", f.path, problem.FileError{Path: f.path, Err: fmt.Errorf("does not parse: %w", err)})
	}
	return doc, nil
}

// Change lets edit change what a file of JSON holds, one change at a time among
// the processes that share the directory, and leaves the rest as the person
// wrote it. The file stays as it was when edit returns an error, which is
// returned: as ErrInvalid when it says that a value of the file has not the
// form it should have, and else as it is. edit must change no other settings
// file.
func (f File) Change(edit func(*Document) error) error {
	return f.Edit(func(text []byte) ([]byte, error) {
		// [DATA-LOSS] a file that does not parse is never written over, so the person's text is kept.
		doc, err := f.parse(text)
		if err != nil {
			return nil, invalid("%v; fix it first", err)
		}
		err = edit(doc)
		if shape, ok := errors.AsType[*shapeError](err); ok {
			return nil, invalid("%s: %v; fix it first", f.path, shape)
		}
		return doc.Text(), err
	})
}
