// Package problem makes the problem of a file or a folder from the error that
// reading it gave.
package problem

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/refusal"
	"github.com/jinhuang712/gotato/models"
)

// FileError is an error of the file or the folder at Path. Its text is that of
// Err and leaves Path out, so an error around it names the path in its own words
// and Of still tells the two apart.
type FileError struct {
	Path string
	Err  error
}

// Error implements error.
func (e FileError) Error() string { return e.Err.Error() }

// Unwrap returns Err.
func (e FileError) Unwrap() error { return e.Err }

// Refusal is a refusal with the code of sentinel, which names path and then says
// err. errors.Is finds both sentinel and err in it.
func Refusal(sentinel *models.RuntimeError, path string, err error) error {
	why := FileError{Path: path, Err: err}
	e := models.ErrorOf(sentinel.Code, path+": "+refusal.Text(why))
	e.Cause = errors.Join(sentinel, why)
	return e
}

// Of is the problem that err is of the file or the folder at path. A FileError
// in err knows its path better: it can be a folder on the way to path.
func Of(path string, err error) contract.Problem {
	if known, ok := errors.AsType[FileError](err); ok {
		path, err = known.Path, known.Err
	}
	return contract.Problem{Path: path, Why: refusal.Text(withoutPath(path, err))}
}

// withoutPath is what the file system says of path in err, without its name, or
// else err. A name within a root is relative, and says less than path.
func withoutPath(path string, err error) error {
	names := func(name string) bool { return name == path || !filepath.IsAbs(name) }
	if at, ok := errors.AsType[*fs.PathError](err); ok && names(at.Path) {
		return at.Err
	}
	if link, ok := errors.AsType[*os.LinkError](err); ok && (names(link.Old) || names(link.New)) {
		return link.Err
	}
	return err
}
