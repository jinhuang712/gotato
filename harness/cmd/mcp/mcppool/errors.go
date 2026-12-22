package mcppool

import (
	"fmt"

	"github.com/jinhuang712/gotato/models"
)

var (
	// ErrNoDir refuses a change when there is no configuration directory to
	// keep the file in.
	ErrNoDir = models.ErrorOf(models.CodeInvalidArgument, "mcp: there is no configuration directory to keep MCP servers in, so none can be added or changed")
	// ErrInvalid is the error of a change that is refused: a name that cannot
	// be part of a tool's name, an entry with neither or both of a command and
	// a URL, a file that does not parse.
	ErrInvalid = models.ErrorOf(models.CodeInvalidArgument, "mcp: the change is refused")
	// ErrNotFound is the error of a name that names no server.
	ErrNotFound = models.ErrorOf(models.CodeNotFound, "mcp: no such server")
)

// fail is an error that carries the code of sentinel and says why in the
// words of detail; errors.Is finds sentinel in it.
func fail(sentinel *models.RuntimeError, format string, args ...any) error {
	e := models.ErrorOf(sentinel.Code, "mcp: "+fmt.Sprintf(format, args...))
	e.Cause = sentinel
	return e
}
