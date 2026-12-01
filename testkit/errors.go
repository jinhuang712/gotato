package testkit

import (
	"io"

	"github.com/jinhuang712/gotato/core"
)

var (
	// ErrScriptExhausted is returned by ReplayModel when the recording runs out.
	// It wraps io.ErrUnexpectedEOF, so errors.Is matches either sentinel.
	ErrScriptExhausted = func() *core.RuntimeError {
		e := core.ErrorOf(core.CodeModelFailure, "testkit: script exhausted")
		e.Cause = io.ErrUnexpectedEOF
		return e
	}()
)
