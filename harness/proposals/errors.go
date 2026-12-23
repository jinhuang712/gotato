package proposals

import (
	"github.com/jinhuang712/gotato/harness/internal/refusal"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/models"
)

var (
	// ErrNotFound reports that no proposal exists with the requested ID.
	ErrNotFound = models.ErrorOf(models.CodeNotFound, "proposals: not found")
	// ErrInvalid reports malformed proposal input, scope, action, or rule fields.
	ErrInvalid = models.ErrorOf(models.CodeInvalidArgument, "proposals: invalid")
	// ErrConflict reports a concurrent rule modification, duplicate rule, or
	// already-settled proposal.
	ErrConflict = models.ErrorOf(models.CodeInvalidState, "proposals: conflict")
)

func invalid(format string, args ...any) error { return refusal.Because(ErrInvalid, format, args...) }

func notFound(format string, args ...any) error {
	return refusal.Because(ErrNotFound, format, args...)
}

func conflict(format string, args ...any) error { return refusal.Because(ErrConflict, format, args...) }

// refusedField is err, which the rules package makes of a field of a proposal,
// as a refusal of the proposal.
func refusedField(err error) error {
	if detail, ok := refusal.Detail(err, rules.ErrInvalid); ok {
		return invalid("%s", detail)
	}
	return invalid("%v", err)
}
