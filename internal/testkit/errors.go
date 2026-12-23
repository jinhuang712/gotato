package testkit

import (
	"io"

	"github.com/jinhuang712/gotato/models"
)

// ErrScriptExhausted is returned by ReplayModel when the recording runs out.
// It wraps io.ErrUnexpectedEOF, so errors.Is matches either sentinel.
var ErrScriptExhausted = &models.RuntimeError{
	Code:    models.CodeModelFailure,
	Message: "testkit: script exhausted",
	Cause:   io.ErrUnexpectedEOF,
}
