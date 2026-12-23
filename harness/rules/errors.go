package rules

import (
	"errors"
	"fmt"

	"github.com/jinhuang712/gotato/harness/internal/refusal"
	"github.com/jinhuang712/gotato/models"
)

var (
	// ErrNotFound reports that no rule file exists for the requested scope and slug.
	ErrNotFound = models.ErrorOf(models.CodeNotFound, "rules: not found")
	// ErrInvalid reports malformed rule input, frontmatter, slug, or path.
	ErrInvalid = models.ErrorOf(models.CodeInvalidArgument, "rules: invalid")
	// ErrConflict reports that a rule file changed concurrently or already exists.
	ErrConflict = models.ErrorOf(models.CodeInvalidState, "rules: conflict")
)

func invalid(format string, args ...any) error { return refusal.Because(ErrInvalid, format, args...) }

func conflict(format string, args ...any) error { return refusal.Because(ErrConflict, format, args...) }

// at is err of the file or the directory path, which it names first. ErrNotFound
// stays bare: the caller named the rule.
func at(path string, err error) error {
	if errors.Is(err, ErrNotFound) {
		return err
	}
	if errors.Is(err, ErrInvalid) {
		return refusal.Of(ErrInvalid, path+": "+refusal.Text(err))
	}
	return fmt.Errorf("%s: %w", path, err)
}
