package gotato

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/jinhuang712/gotato/core"
)

// ErrorCode says what kind of failure a RuntimeError is. The values are the
// Code constants, and the same strings appear in JSON, so a caller can match on
// them.
type ErrorCode = core.ErrorCode

// The error codes. Each value is the string that appears in JSON; core
// declares each one and says what it means.
const (
	CodeInvalidArgument       = core.CodeInvalidArgument
	CodeInvalidState          = core.CodeInvalidState
	CodeBusy                  = core.CodeBusy
	CodeSessionClosed         = core.CodeSessionClosed
	CodeSessionClosing        = core.CodeSessionClosing
	CodeModelFailure          = core.CodeModelFailure
	CodeContextOverflow       = core.CodeContextOverflow
	CodeModelProtocolFailure  = core.CodeModelProtocolFailure
	CodeToolResolutionFailure = core.CodeToolResolutionFailure
	CodeToolArgumentFailure   = core.CodeToolArgumentFailure
	CodeToolExecutionFailure  = core.CodeToolExecutionFailure
	CodeToolNotLoaded         = core.CodeToolNotLoaded
	CodeExtensionFailure      = core.CodeExtensionFailure
	CodeLimitExceeded         = core.CodeLimitExceeded
	CodeCanceled              = core.CodeCanceled
	CodeDeadlineExceeded      = core.CodeDeadlineExceeded
	CodeInternalInvariant     = core.CodeInternalInvariant
	CodeNotSupported          = core.CodeNotSupported
	CodeConflict              = core.CodeConflict
	CodeStoreFailure          = core.CodeStoreFailure
	CodeNotFound              = core.CodeNotFound
)

// ErrorCodes lists every ErrorCode of the core, so a layer that maps codes (a
// transport, a CLI) can check that it maps each one. The codes of package
// host, which only a Runner makes, are host.ErrorCodes.
func ErrorCodes() []core.ErrorCode { return core.ErrorCodes() }

// RuntimeError is the one error a Gotato layer returns: its Code, and whether
// its request did not run (NotRun) and whether it may succeed when sent again
// (Retryable).
type RuntimeError = core.RuntimeError

// runtimeError builds a RuntimeError with the defaults of its code, as
// ErrorOf does, and with the operation and the cause.
func runtimeError(code core.ErrorCode, operation, message string, cause error) *core.RuntimeError {
	e := core.ErrorOf(code, message)
	e.Operation, e.Cause = operation, cause
	return e
}

// NotRun reports whether err says its request did not run: nothing with side
// effects happened, so sending the same request to another Instance cannot
// run it twice.
func NotRun(err error) bool { return core.NotRun(err) }

// Retryable reports whether err says the same request, sent again later, may
// succeed.
func Retryable(err error) bool { return core.Retryable(err) }

// ErrorOf builds a typed error for a layer outside Core, with the defaults of
// its code.
func ErrorOf(code core.ErrorCode, message string) *core.RuntimeError {
	return core.ErrorOf(code, message)
}

// IsCode reports whether err is, or wraps, a RuntimeError with the given code.
func IsCode(err error, code core.ErrorCode) bool { return core.IsCode(err, code) }

func codeForContext(err error) core.ErrorCode {
	if errors.Is(err, context.DeadlineExceeded) {
		return core.CodeDeadlineExceeded
	}
	return core.CodeCanceled
}

var (
	// ErrEventsLost ends a Subscription that needs Events its source no longer
	// holds.
	//
	// Its code is cannot_resume, which is also the code of a stream the host
	// cannot resume (host.CodeCannotResume): the same string, so a transport
	// answers both alike. The core states it as a string because the code is
	// the host's.
	ErrEventsLost = core.ErrorOf(core.ErrorCode("cannot_resume"), "gotato: the Events this subscriber missed are no longer available")
)

// contextFailure returns the RuntimeError of an ended ctx, and nil while it
// is live.
func contextFailure(ctx context.Context, operation string) *core.RuntimeError {
	if err := ctx.Err(); err != nil {
		return runtimeError(codeForContext(err), operation, err.Error(), err)
	}
	return nil
}

// classifyModelError turns an error from a Model into a RuntimeError: a
// cancellation, a context overflow, or a Model failure that may be retryable.
//
// A context error counts as the caller's only when a context of the call
// really ended: runCtx is the Run's, modelCtx the call's, which also ends at
// the ModelCallDeadline (limit, when positive) or at an Interrupt. A Model
// that returns a context error of its own (an HTTP client timeout) while
// neither ended has failed, and a timeout is retryable.
func classifyModelError(err error, runCtx, modelCtx context.Context, limit time.Duration) *core.RuntimeError {
	if err == nil {
		return runtimeError(core.CodeModelFailure, "Model", "unknown Model failure", nil)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return classifyModelContextError(err, runCtx, modelCtx, limit)
	}
	return classifyModelFailure(err)
}

// classifyModelContextError classifies a context error a Model returned: the
// caller's cancellation when a context of the call ended, a Model failure
// otherwise.
func classifyModelContextError(err error, runCtx, modelCtx context.Context, limit time.Duration) *core.RuntimeError {
	// Only the text of a context that really ended is used: the Model's
	// own error may carry what a client must not read, and stays on the
	// Cause.
	if cause := runCtx.Err(); cause != nil {
		return runtimeError(codeForContext(cause), "Model", cause.Error(), err)
	}
	if cause := modelCtx.Err(); cause != nil {
		failure := runtimeError(codeForContext(cause), "Model", cause.Error(), err)
		if limit > 0 && errors.Is(cause, context.DeadlineExceeded) {
			failure.Message = "model call exceeded ModelCallDeadline"
			failure.Details = map[string]string{"limit": limit.String()}
		}
		return failure
	}
	failure := runtimeError(core.CodeModelFailure, "Model", PublicText(err, "model call failed"), err)
	// [FAILURE-CLASS] a timeout the Model returned while no context of the call ended is a retryable Model failure, not the caller's cancellation.
	failure.Retryable = errors.Is(err, context.DeadlineExceeded)
	return failure
}

// classifyModelFailure classifies an error a Model returned that is not a
// context error.
func classifyModelFailure(err error) *core.RuntimeError {
	// A Model that finds its reply broken (a stream that ends with a finish
	// reason nobody knows), or a request it cannot send as set, says so with
	// a code of its own, and the Run keeps it.
	var coded *core.RuntimeError
	if errors.As(err, &coded) && coded != nil && (coded.Code == core.CodeModelProtocolFailure || coded.Code == core.CodeNotSupported) {
		return coded
	}
	var overflow interface{ ContextOverflow() bool }
	if errors.As(err, &overflow) && overflow.ContextOverflow() {
		return runtimeError(core.CodeContextOverflow, "Model", PublicText(err, "the request is longer than the model accepts"), err)
	}
	// [SECURITY] a Model's error can carry a host, a query or a secret, and Message reaches clients.
	failure := runtimeError(core.CodeModelFailure, "Model", PublicText(err, "model call failed"), err)
	// A Model that knows the failure is transient (a rate limit, an overload,
	// a broken stream) says so with `Retryable() bool`, as model.Error's
	// Error does. The Model was called, so the request is not "not run".
	var transient interface{ Retryable() bool }
	// [FAILURE-CLASS] a Model failure is Retryable only when the Model says so.
	if errors.As(err, &transient) && transient.Retryable() {
		failure.Retryable = true
	}
	return failure
}

// asError returns failure as an error that is nil when failure is nil. Code
// that holds a *RuntimeError and hands it on as an error goes through it, so
// a nil failure never becomes a non-nil error (the typed-nil trap).
func asError(failure *core.RuntimeError) error {
	if failure == nil {
		return nil
	}
	return failure
}

// asRuntimeError returns err as a *RuntimeError, wrapping any other error as
// an internal invariant failure.
func asRuntimeError(err error) *core.RuntimeError {
	if err == nil {
		return nil
	}
	if runtimeErr, ok := errors.AsType[*core.RuntimeError](err); ok {
		return runtimeErr
	}
	return runtimeError(core.CodeInternalInvariant, "Core", PublicText(err, "internal error"), err)
}

// panicError is a panic of code the host supplied (a Model, a Journal, a
// Transcript), as an error. Its Public text is fixed, so a RuntimeError built
// from it has a Message a client may read; what it panicked with, and the
// stack, are in Error() on the Cause, for logs.
type panicError struct {
	what  string
	value any
	stack []byte
}

func (e *panicError) Error() string  { return fmt.Sprintf("%s panic: %v\n%s", e.what, e.value, e.stack) }
func (e *panicError) Public() string { return e.what + " panic" }

// recoverPanic is deferred by a call into host code: a panic becomes *err, so
// one faulty Model or store cannot take down the process, as a faulty
// extension or Tool cannot.
// [LIVENESS] a panic in host code would end the Session goroutine and the process instead of failing one call.
func recoverPanic(what string, err *error) {
	if recovered := recover(); recovered != nil {
		*err = &panicError{what: what, value: recovered, stack: debug.Stack()}
	}
}

// callHost runs one call into host code; a panic in it is the error it
// returns, a *panicError whose Public text is "<what> panic".
func callHost(what string, call func() error) (err error) {
	defer recoverPanic(what, &err)
	return call()
}
