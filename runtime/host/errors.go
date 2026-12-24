package host

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

var (
	// ErrBusy is returned when a Session already has a Run in flight and the
	// policy is QueuePolicyReject.
	ErrBusy = models.ErrorOf(models.CodeBusy, "host: session has a run in flight")

	// ErrCapacity is returned when MaxActiveRuns is reached.
	// It is refused at admission, so the Run is not run, and another Instance, or
	// this one later, may take it.
	ErrCapacity = refusedAtAdmission(models.ErrorOf(models.CodeLimitExceeded, "host: maximum active runs reached"))

	// ErrOverloaded is returned when the Instance is at its MaxActiveSessions and
	// the Run would activate another Session. The Run did not start and nothing
	// was written, so it is safe to send again to another Instance.
	ErrOverloaded = errorOf(CodeOverloaded, "host: this instance is at its limit of active sessions")

	// ErrUnknownAgent is returned for an unregistered Agent name.
	// The Run is refused before it starts, so it is not run.
	ErrUnknownAgent = notRunError(models.ErrorOf(models.CodeInvalidArgument, "host: unknown agent"))

	// ErrUnknownTask is returned when a request names a TaskSpec nothing is
	// registered under. It is refused before anything is written, so it is not run.
	ErrUnknownTask = notRunError(models.ErrorOf(models.CodeInvalidArgument, "host: unknown task"))

	// ErrReservedKey is returned when a caller sets a Session metadata key under
	// ReservedPrefix ("gotato."): every call that takes metadata refuses it
	// before anything is written, as invalid_argument (HTTP 400), and the error
	// names the key. Those keys are the Runner's: the Agent changes only by
	// RunRequest.Agent, a Tool is switched only by SetToolActive, and the cache
	// key is set only by CreateSession and Fork. Match it with errors.Is.
	ErrReservedKey = notRunError(models.ErrorOf(models.CodeInvalidArgument, "host: a metadata key under \"gotato.\" belongs to the Runner"))

	// ErrSessionExists is returned when an explicit Session ID is already taken.
	// It has its own code, already_exists, so a client can tell "the ID is
	// taken" from the other invalid_state answers without reading the message.
	ErrSessionExists = errorOf(CodeAlreadyExists, "host: session already exists")

	// ErrDraining refuses a new Run, and taking a Session over from another
	// Instance, once the Runner drains.
	ErrDraining = errorOf(CodeDraining, "host: draining")

	// ErrNotPersisted reports that a write of a Run failed, so the Record does not
	// hold the Run. The Run outcome is still returned, settled as core.RunStatusFailed
	// with store_failure; callers must treat the Session state as lost. A Run whose
	// only failed write is the release of the Session keeps its status and
	// returns no error: its Events are all stored.
	ErrNotPersisted = notPersistedSentinel()

	// ErrCannotResume is returned by StreamSession when the position a client
	// holds no longer means what it did: the Record's epoch is not the one the
	// client saw, because the Record was deleted and created again under the same
	// ID, or the number is past the Record's last Event. The client starts over
	// from the first Event.
	ErrCannotResume = errorOf(CodeCannotResume, "host: the stream cannot resume from that position")

	// ErrNoRun is returned by AbortSession, PauseSession, ResumeSession,
	// PauseState, Withdraw, and Send with QueueOnly when no Run is going on the
	// Session, here or on the Instance that writes it: there is nothing to stop
	// or to pause, no message waits, and no Run is started. A call that names a
	// Run gets it too when another Run is going and not that one, and so does a
	// PauseSession of a closed Runner, which pauses nothing more.
	ErrNoRun = models.ErrorOf(models.CodeInvalidState, "host: session has no active run")

	// errRunOver tells a call that had found a Run that the Run takes nothing
	// more: the caller looks again (gone).
	errRunOver = models.ErrorOf(models.CodeInvalidState, "host: the run is over")
)

// refusedAtAdmission marks a refusal made before a Run started: nothing ran,
// and the same request may succeed elsewhere or later.
func refusedAtAdmission(e *models.RuntimeError) *models.RuntimeError {
	e.NotRun, e.Retryable = true, true
	return e
}

// notRunError marks a refusal made before a Run started.
func notRunError(e *models.RuntimeError) *models.RuntimeError {
	e.NotRun = true
	return e
}

// notPersistedSentinel builds ErrNotPersisted. It carries store_failure, and is
// not retryable by itself: the Run may have run.
func notPersistedSentinel() *models.RuntimeError {
	e := models.ErrorOf(models.CodeStoreFailure, "host: session was not persisted")
	e.Retryable = false
	return e
}

// notPersistedError is ErrNotPersisted joined to the store failure that caused it.
// Its message is the sentinel's and the failure's; the failure comes first in
// the chain, so errors.As reads its code and Retryable, and errors.Is matches
// both.
type notPersistedError struct{ cause error }

func (e notPersistedError) Error() string   { return ErrNotPersisted.Error() + ": " + e.cause.Error() }
func (e notPersistedError) Unwrap() []error { return []error{e.cause, ErrNotPersisted} }

// markedError is an error of a request of which nothing ran. It reads as the error
// it is made of, and errors.As finds the marked copy first.
type markedError struct {
	error

	marked *models.RuntimeError
}

func (e markedError) Unwrap() []error { return []error{e.marked, e.error} }

// asNotRun marks err as the refusal of a request of which nothing ran, where the
// place that returns it knows so and the one that made it could not. An error
// with no code, such as that of the caller's own context, is returned as it is.
func asNotRun(err error) error {
	typed, ok := errors.AsType[*models.RuntimeError](err)
	if !ok || typed.NotRun {
		return err
	}
	marked := *typed
	marked.NotRun = true
	return markedError{err, &marked}
}

// storeFailureOf classifies an error of a store call that made no Run write:
// a load, a create, a claim, a heartbeat, a delete. A store's raw error becomes
// store_failure, retryable, and marked not run, since nothing of a Run had
// happened, so a caller can send the request elsewhere; the refusal of the
// Instance's own guard is marked too. Any other error that is typed already is
// the store's answer, such as not_found and conflict, and is returned as it is,
// and so is an error of the caller's own context.
func storeFailureOf(ctx context.Context, err error) error {
	if err == nil || ctx.Err() != nil {
		return err
	}
	if typed, ok := errors.AsType[*models.RuntimeError](err); ok {
		if typed.Code == models.CodeStoreFailure || lapsed(err) {
			return asNotRun(err)
		}
		return err
	}
	failure := models.ErrorOf(models.CodeStoreFailure, "host: the store could not be reached")
	failure.Operation, failure.Cause, failure.NotRun = "host.Store", err, true
	return failure
}

// refuseReserved is ErrReservedKey, naming the first key of the metadata given
// (in key order) that lies under ReservedPrefix, or nil when none does. Every
// path that takes a caller's metadata calls it before it writes anything.
func refuseReserved(given ...map[string]string) error {
	for _, metadata := range given {
		for _, key := range slices.Sorted(maps.Keys(metadata)) {
			if strings.HasPrefix(key, ReservedPrefix) {
				return fmt.Errorf("%w: %q", ErrReservedKey, key)
			}
		}
	}
	return nil
}

// The error codes only a Runner makes (decision 048). They are models.ErrorCode
// values, which a client reads in JSON as it reads the core's; they are the
// host's because the core never returns one.
const (
	// CodeNotWriter means a message for a Run reached an Instance that is not
	// the Run's writer. The message did not run, and sent again to the
	// writer, whose advertised address is in Details["writer"] when it has
	// one, it may succeed.
	CodeNotWriter models.ErrorCode = "not_writer"
	// CodeDraining means the Instance is draining and takes no new Run. The
	// request did not run, so another Instance can serve it.
	CodeDraining models.ErrorCode = "draining"
	// CodeOverloaded means an Instance is past its hard limit and refused to
	// activate a new Session. The request did not run, so sending it to
	// another Instance cannot run it twice.
	CodeOverloaded models.ErrorCode = "overloaded"
	// CodeCannotResume means a stream cannot go on from the position a client
	// holds: the Record is not the one it saw, or the number is past its last
	// Event. The client starts over from the first Event. core.ErrEventsLost,
	// the end of a Subscription that needs Events its source no longer holds,
	// carries the same string.
	CodeCannotResume models.ErrorCode = "cannot_resume"
	// CodeAlreadyExists means a Session with the ID the caller chose exists
	// already, so a create or a fork with that ID did nothing. The ID is taken:
	// choose another, or use the Session that has it.
	CodeAlreadyExists models.ErrorCode = "already_exists"
)

// ErrorCodes lists the codes of the host, so a layer that maps codes (a
// transport, a CLI) can check that it maps each one, beside models.ErrorCodes,
// which lists those of the core. A new code is added here too; a test fails
// when it is not.
func ErrorCodes() []models.ErrorCode {
	return []models.ErrorCode{CodeNotWriter, CodeDraining, CodeOverloaded, CodeCannotResume, CodeAlreadyExists}
}

// errorOf builds an error of one of the host's codes with what the code
// says about the request, which models.ErrorOf knows for the core's codes only:
//
//	code             not run  retryable
//	draining         yes      yes (on another Instance)
//	overloaded       yes      yes (on another Instance)
//	not_writer       yes      yes (at the writer)
//
// cannot_resume and already_exists are neither: the client starts over or
// chooses another ID.
func errorOf(code models.ErrorCode, message string) *models.RuntimeError {
	e := models.ErrorOf(code, message)
	switch code {
	case CodeDraining, CodeOverloaded, CodeNotWriter:
		e.NotRun, e.Retryable = true, true
	}
	return e
}

// foreignError builds the RuntimeError of a failure whose text the host did
// not write (a Store's error, say). Message reaches HTTP clients, so it is the
// text of a core.PublicError that err is or wraps, else the fixed fallback;
// err itself stays on the Cause for logs.
// [SECURITY] a Store's or Model's error can carry a DSN, a path or a secret, and Message reaches HTTP clients.
func foreignError(code models.ErrorCode, fallback string, err error) *models.RuntimeError {
	e := models.ErrorOf(code, core.PublicText(err, fallback))
	e.Cause = err
	return e
}
