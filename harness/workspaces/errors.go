package workspaces

import (
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
	"github.com/jinhuang712/gotato/models"
)

var (
	// ErrNoDir refuses a change when there is no configuration directory to
	// keep Workspaces in.
	ErrNoDir = settingsfile.ErrNoDir
	// ErrInvalid is the error of a change that is refused: a name that is
	// blank, a folder that is not absolute, a file that does not parse.
	ErrInvalid = settingsfile.ErrInvalid
	// ErrNotFound is the error of an ID that names no Workspace.
	ErrNotFound = models.ErrorOf(models.CodeNotFound, "no such Workspace")
	// ErrConflict is the error of a change of the rules that started from a
	// text the file no longer holds.
	ErrConflict = models.ErrorOf(models.CodeConflict, "the rules were changed meanwhile")
)
