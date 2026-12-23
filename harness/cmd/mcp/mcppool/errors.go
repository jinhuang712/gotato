package mcppool

import (
	"fmt"

	"github.com/jinhuang712/gotato/harness/internal/refusal"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
	"github.com/jinhuang712/gotato/models"
)

var (
	// ErrNoDir refuses a change when there is no configuration directory to
	// keep the file in.
	ErrNoDir = settingsfile.ErrNoDir
	// ErrInvalid is the error of a change that is refused: a name that cannot
	// be part of a tool's name, an entry with neither or both of a command and
	// a URL, a file that does not parse.
	ErrInvalid = settingsfile.ErrInvalid
	// ErrNotFound is the error of a name that names no server.
	ErrNotFound = models.ErrorOf(models.CodeNotFound, "mcp: no such server")
)

// fail is an error that carries the code of sentinel and says why in the
// words of format; errors.Is finds sentinel in it.
func fail(sentinel *models.RuntimeError, format string, args ...any) error {
	return refusal.Of(sentinel, "mcp: "+fmt.Sprintf(format, args...))
}
