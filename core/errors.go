package core

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// runtimeError builds a RuntimeError with the defaults of its code, as
// ErrorOf does, and with the operation and the cause.
func runtimeError(code models.ErrorCode, operation, message string, cause error) *models.RuntimeError {
	e := models.ErrorOf(code, message)
	e.Operation, e.Cause = operation, cause
	return e
}

// notInFlight is the error of an operation on a Run that is not in flight: it
// is over, or it was never the Session's.
func notInFlight(operation string) *models.RuntimeError {
	return runtimeError(models.CodeInvalidState, operation, "the Run is not in flight", nil)
}

func codeForContext(err error) models.ErrorCode {
	if errors.Is(err, context.DeadlineExceeded) {
		return models.CodeDeadlineExceeded
	}
	return models.CodeCanceled
}

var (
	// ErrEventsLost ends a Subscription that needs Events its source no longer
	// holds.
	//
	// Its code is cannot_resume, which is also the code of a stream the host
	// cannot resume (host.CodeCannotResume): the same string, so a transport
	// answers both alike. The core states it as a string because the code is
	// the host's.
	ErrEventsLost = models.ErrorOf("cannot_resume", "gotato: the Events this subscriber missed are no longer available")

	// errFinalWriteTimeout is the cause of a finalContext that ran out of time.
	errFinalWriteTimeout = errors.New("the Run's last write took too long")
)

// contextFailure returns the RuntimeError of an ended ctx, and nil while it
// is live.
func contextFailure(ctx context.Context, operation string) *models.RuntimeError {
	if err := ctx.Err(); err != nil {
		return runtimeError(codeForContext(err), operation, err.Error(), err)
	}
	return nil
}

// stoppedBy is the RuntimeError of a call that failed with err because its ctx
// ended, with the code that says so, and nil when err is a failure of its own.
// The end of a last write (finalContext) is the store's failure to answer in
// time, and not a stop that anybody asked for.
func stoppedBy(ctx context.Context, operation string, err error) *models.RuntimeError {
	if ctx.Err() == nil || errors.Is(context.Cause(ctx), errFinalWriteTimeout) || !isContextError(err) {
		return nil
	}
	return runtimeError(codeForContext(ctx.Err()), operation, ctx.Err().Error(), err)
}

// isContextError reports whether err is, or wraps, the error of an ended ctx.
func isContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// classifyModelError turns an error from a Model into a RuntimeError: a
// cancellation, a context overflow, or a Model failure that may be retryable.
//
// A context error counts as the caller's only when a context of the call
// really ended: runCtx is the Run's, modelCtx the call's, which also ends at
// the ModelCallDeadline (limit, when positive) or at an Interrupt. A Model
// that returns a context error of its own (an HTTP client timeout) while
// neither ended has failed, and a timeout is retryable.
func classifyModelError(runCtx, modelCtx context.Context, limit time.Duration, err error) *models.RuntimeError {
	if isContextError(err) {
		return classifyModelContextError(runCtx, modelCtx, limit, err)
	}
	return classifyModelFailure(err)
}

// classifyModelContextError classifies a context error a Model returned: the
// caller's cancellation when a context of the call ended, a Model failure
// otherwise.
func classifyModelContextError(runCtx, modelCtx context.Context, limit time.Duration, err error) *models.RuntimeError {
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
	failure := runtimeError(models.CodeModelFailure, "Model", PublicText(err, "model call failed"), err)
	// [FAILURE-CLASS] a timeout the Model returned while no context of the call ended is a retryable Model failure, not the caller's cancellation.
	failure.Retryable = errors.Is(err, context.DeadlineExceeded)
	return failure
}

// codesOfAModel are the codes by which a Model says what is wrong, which the Run
// keeps: a reply that breaks the rules of its stream, and a request that cannot
// be sent as it is or as it was set.
var codesOfAModel = []models.ErrorCode{models.CodeModelProtocolFailure, models.CodeInvalidArgument, models.CodeNotSupported}

// classifyModelFailure classifies an error a Model returned that is not a
// context error.
func classifyModelFailure(err error) *models.RuntimeError {
	if coded, _ := errors.AsType[*models.RuntimeError](err); coded != nil && slices.Contains(codesOfAModel, coded.Code) {
		return coded
	}
	if overflow, ok := errors.AsType[overflowing](err); ok && overflow.ContextOverflow() {
		return runtimeError(models.CodeContextOverflow, "Model", PublicText(err, "the request is longer than the model accepts"), err)
	}
	// [SECURITY] a Model's error can carry a host, a query or a secret, and Message reaches clients.
	failure := runtimeError(models.CodeModelFailure, "Model", PublicText(err, "model call failed"), err)
	// A Model that knows the failure is transient (a rate limit, an overload,
	// a broken stream) says so with `Retryable() bool`, as wire.Error does. The
	// Model was called, so the request is not "not run".
	// [FAILURE-CLASS] a Model failure is Retryable only when the Model says so.
	if transient, ok := errors.AsType[retryable](err); ok {
		failure.Retryable = transient.Retryable()
	}
	return failure
}

// overflowing is an error of a Model that can say the request was longer than
// the model accepts.
type overflowing interface {
	error
	ContextOverflow() bool
}

// retryable is an error of a Model that can say another try may succeed.
type retryable interface {
	error
	Retryable() bool
}

// asError returns failure as an error that is nil when failure is nil. Code
// that holds a *RuntimeError and hands it on as an error goes through it, so
// a nil failure never becomes a non-nil error (the typed-nil trap).
func asError(failure *models.RuntimeError) error {
	if failure == nil {
		return nil
	}
	return failure
}

// asRuntimeError returns err as a *RuntimeError, wrapping any other error as
// an internal invariant failure.
func asRuntimeError(err error) *models.RuntimeError {
	if err == nil {
		return nil
	}
	if runtimeErr, ok := errors.AsType[*models.RuntimeError](err); ok {
		return runtimeErr
	}
	return runtimeError(models.CodeInternalInvariant, "Core", PublicText(err, "internal error"), err)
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

// recoverPanic is deferred by a call into host code: a panic becomes *err.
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

// askHost is callHost for a call that also returns a value.
func askHost[T any](what string, call func() (T, error)) (result T, err error) {
	defer recoverPanic(what, &err)
	return call()
}

// hostValue is callHost for a call that returns a value and cannot fail but by a
// panic.
func hostValue[T any](what string, call func() T) (T, error) {
	return askHost(what, func() (T, error) { return call(), nil })
}
