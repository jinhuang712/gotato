package workspaces

import (
	"fmt"

	"github.com/jinhuang712/gotato/models"
)

var (
	// ErrNoDir refuses a change when there is no configuration directory to
	// keep Workspaces in.
	ErrNoDir = models.ErrorOf(models.CodeInvalidArgument, "workspaces: there is no configuration directory to keep Workspaces in, so none can be made or changed")
	// ErrInvalid is the error of a change that is refused: a name that is
	// blank, a folder that is not absolute, a file that does not parse.
	ErrInvalid = models.ErrorOf(models.CodeInvalidArgument, "workspaces: the change is refused")
	// ErrNotFound is the error of an ID that names no Workspace.
	ErrNotFound = models.ErrorOf(models.CodeNotFound, "workspaces: no such Workspace")
	// ErrConflict is the error of a change of the rules that started from a
	// text the file no longer holds.
	ErrConflict = models.ErrorOf(models.CodeConflict, "workspaces: the rules were changed meanwhile")
)

// fail is an error that carries the code of sentinel and says why in the
// words of detail; errors.Is finds sentinel in it.
func fail(sentinel *models.RuntimeError, format string, args ...any) error {
	e := models.ErrorOf(sentinel.Code, "workspaces: "+fmt.Sprintf(format, args...))
	e.Cause = sentinel
	return e
}
