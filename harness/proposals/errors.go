package proposals

import (
	"github.com/jinhuang712/gotato/harness/internal/refusal"
	"github.com/jinhuang712/gotato/models"
)

var (
	// ErrNotFound reports that no proposal exists with the requested ID.
	ErrNotFound = models.ErrorOf(models.CodeNotFound, "no such proposal")
	// ErrInvalid reports malformed proposal input, scope, action, or rule fields.
	ErrInvalid = models.ErrorOf(models.CodeInvalidArgument, "the proposal is not valid")
	// ErrConflict reports a concurrent rule modification, duplicate rule, or
	// already-settled proposal.
	ErrConflict = models.ErrorOf(models.CodeInvalidState, "the rule was changed meanwhile, or the proposal is settled")
)

func invalid(format string, args ...any) error { return refusal.Of(ErrInvalid, format, args...) }

func notFound(format string, args ...any) error {
	return refusal.Of(ErrNotFound, format, args...)
}

func conflict(format string, args ...any) error { return refusal.Of(ErrConflict, format, args...) }

// refusedField is err, which the rules package makes of a field of a proposal,
// as a refusal of the proposal.
func refusedField(err error) error { return invalid("%s", refusal.Text(err)) }
