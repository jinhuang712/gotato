package settingsfile

import (
	"errors"
	"fmt"

	"github.com/jinhuang712/gotato/harness/internal/refusal"
	"github.com/jinhuang712/gotato/models"
)

var (
	// ErrNoDir refuses a change when there is no configuration directory to
	// keep the file in.
	ErrNoDir = models.ErrorOf(models.CodeInvalidArgument, "there is no configuration directory to keep the settings in, so nothing can be changed")
	// ErrInvalid is the error of a file whose text is not what it should be,
	// which the person puts right. A file that cannot be read or written is
	// another error, with no code.
	ErrInvalid = models.ErrorOf(models.CodeInvalidArgument, "the settings are not valid")

	errNull = errors.New("root value is null")
)

// shapeError says that the value at a path of a Document is not of the form a
// reader or a change needs.
type shapeError struct{ text string }

func (e *shapeError) Error() string { return e.text }

// invalid is ErrInvalid with the words that say what is wrong with the file.
func invalid(format string, args ...any) error {
	return refusal.Of(ErrInvalid, fmt.Sprintf(format, args...))
}
