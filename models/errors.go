package models

import (
	"errors"
	"fmt"
)

// ErrorCode says what kind of failure a RuntimeError is. The values are the
// Code constants, and the same strings appear in JSON, so a caller can match on
// them.
type ErrorCode string

// The error codes. Each value is the string that appears in JSON.
const (
	CodeInvalidArgument ErrorCode = "invalid_argument"
	CodeInvalidState    ErrorCode = "invalid_state"
	// CodeBusy means the Session has a Run in flight, here or on another
	// Instance. The request did not run; it may succeed once that Run ends.
	CodeBusy           ErrorCode = "busy"
	CodeSessionClosed  ErrorCode = "session_closed"
	CodeSessionClosing ErrorCode = "session_closing"
	CodeModelFailure   ErrorCode = "model_failure"
	// CodeContextOverflow means the Model refused a request as longer than its
	// context window. A Model reports it by returning an error with a
	// `ContextOverflow() bool` method that answers true, as wire.Error's
	// Error does; any other Model failure is CodeModelFailure. A request
	// refused before any output is compacted and sent again once. A reply
	// that overflows after some text ends the Run with this code and keeps the
	// text as a Cut-off reply: the compaction before every model call leaves
	// room for a reply, so the next message compacts first and the Session
	// goes on.
	CodeContextOverflow       ErrorCode = "context_overflow"
	CodeModelProtocolFailure  ErrorCode = "model_protocol_failure"
	CodeToolResolutionFailure ErrorCode = "tool_resolution_failure"
	CodeToolArgumentFailure   ErrorCode = "tool_argument_failure"
	CodeToolExecutionFailure  ErrorCode = "tool_execution_failure"
	// CodeToolNotLoaded is the Code of a failed Tool Result for a call to a
	// catalog Tool the Model had not loaded: the call did not run, the Tool is
	// loaded now, and the Model may call it again. It never ends a Run.
	CodeToolNotLoaded     ErrorCode = "tool_not_loaded"
	CodeExtensionFailure  ErrorCode = "extension_failure"
	CodeLimitExceeded     ErrorCode = "limit_exceeded"
	CodeCanceled          ErrorCode = "canceled"
	CodeDeadlineExceeded  ErrorCode = "deadline_exceeded"
	CodeInternalInvariant ErrorCode = "internal_invariant"
	CodeNotSupported      ErrorCode = "not_supported"
	// CodeConflict means another writer wrote to the Session's Record first:
	// a stale copy can never overwrite a newer one.
	CodeConflict ErrorCode = "conflict"
	// CodeStoreFailure means the store could not write a Session's Record.
	CodeStoreFailure ErrorCode = "store_failure"
	// CodeNotFound means the Session (or the Record it names) does not exist.
	// The request did not run, and sending it again changes nothing.
	// record.ErrNotFound carries it.
	CodeNotFound ErrorCode = "not_found"
)

// ErrorCodes lists every ErrorCode of the core, so a layer that maps codes (a
// transport, a CLI) can check that it maps each one. A new code is added here
// too; a test fails when it is not. The codes of package host, which only a
// Runner makes, are host.ErrorCodes.
func ErrorCodes() []ErrorCode {
	return []ErrorCode{
		CodeInvalidArgument, CodeInvalidState, CodeBusy, CodeSessionClosed, CodeSessionClosing,
		CodeModelFailure, CodeContextOverflow, CodeModelProtocolFailure,
		CodeToolResolutionFailure, CodeToolArgumentFailure, CodeToolExecutionFailure, CodeToolNotLoaded,
		CodeExtensionFailure, CodeLimitExceeded, CodeCanceled, CodeDeadlineExceeded,
		CodeInternalInvariant, CodeNotSupported, CodeConflict, CodeStoreFailure,
		CodeNotFound,
	}
}

// RuntimeError is the one error a Gotato layer returns. Besides its Code it
// answers two questions, set where the error is made and never guessed by a
// caller or a transport:
//
//   - NotRun: nothing with side effects happened, so the same request sent to
//     another Instance cannot run twice.
//   - Retryable: the same request sent again later, here or elsewhere, may
//     succeed.
//
// Read them through the NotRun and Retryable functions, which look through
// wrapped errors.
type RuntimeError struct {
	Code      ErrorCode         `json:"code"`
	Operation string            `json:"operation,omitempty"`
	Message   string            `json:"message"`
	Retryable bool              `json:"retryable,omitempty"`
	NotRun    bool              `json:"not_run,omitempty"`
	Details   map[string]string `json:"details,omitempty"`
	Cause     error             `json:"-"`
}

func (e *RuntimeError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Operation == "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("%s (%s): %s", e.Code, e.Operation, e.Message)
}

func (e *RuntimeError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// Is reports whether target is a code-only *RuntimeError (one with no Message,
// as in &RuntimeError{Code: CodeBusy}) with the same Code. A target with a
// Message is a sentinel built with ErrorOf, and errors.Is matches it by
// identity alone, through the chain, so two sentinels that share a code are
// told apart. To match any error of a code, use IsCode.
func (e *RuntimeError) Is(target error) bool {
	if e == nil {
		return false
	}
	var other *RuntimeError
	if !errors.As(target, &other) {
		return false
	}
	if other == nil || other.Message != "" {
		return false
	}
	return e.Code == other.Code
}

func runtimeError(code ErrorCode, operation, message string, cause error) *RuntimeError {
	e := &RuntimeError{Code: code, Operation: operation, Message: message, Cause: cause}
	e.applyDefaults()
	return e
}

// applyDefaults sets NotRun and Retryable for the codes whose answer is the
// same wherever they are made:
//
//	code             not run  retryable
//	busy             yes      yes (after the Run in flight)
//	not_found        yes      no
//	session_closing  yes      no
//	session_closed   yes      no
//	store_failure    unknown  yes
//
// Any other code is neither: it is set by the place that knows better, such
// as a model failure the provider calls retryable. The codes of package host
// (draining, overloaded, not_writer) are set where the host package makes them.
func (e *RuntimeError) applyDefaults() {
	switch e.Code {
	case CodeBusy:
		e.NotRun, e.Retryable = true, true
	case CodeNotFound, CodeSessionClosing, CodeSessionClosed:
		e.NotRun = true
	case CodeStoreFailure:
		e.Retryable = true
	}
}

// NotRun reports whether err says its request did not run: nothing with side
// effects happened, so sending the same request to another Instance cannot
// run it twice. It is false for nil, for an error that is not a *RuntimeError,
// and for one that does not say so.
func NotRun(err error) bool {
	var re *RuntimeError
	return errors.As(err, &re) && re != nil && re.NotRun
}

// Retryable reports whether err says the same request, sent again later, may
// succeed. It is false for nil and for an error that does not say so.
func Retryable(err error) bool {
	var re *RuntimeError
	return errors.As(err, &re) && re != nil && re.Retryable
}

// ErrorOf builds a typed error for a layer outside Core. The host package,
// protocol adapters, and applications classify their own failures with the
// same codes so a caller reads one error vocabulary across the whole boundary.
func ErrorOf(code ErrorCode, message string) *RuntimeError {
	e := &RuntimeError{Code: code, Message: message}
	e.applyDefaults()
	return e
}

// IsCode reports whether err is, or wraps, a RuntimeError with the given code.
func IsCode(err error, code ErrorCode) bool {
	var re *RuntimeError
	return errors.As(err, &re) && re != nil && re.Code == code
}
