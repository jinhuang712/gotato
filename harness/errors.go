package harness

import (
	"context"
	"errors"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// What a request names that is not there.
var (
	// errNoRoute answers a path no route of the Daemon serves.
	errNoRoute = models.ErrorOf(contract.CodeNoRoute, "no such route")
	// errNoProvider answers a route of a provider that does not exist.
	errNoProvider = models.ErrorOf(models.CodeNotFound, "no such provider")
	// errNoMCPServer refuses the switch of a server that no Session has.
	errNoMCPServer = models.ErrorOf(models.CodeNotFound, "no such MCP server")
	// errNoSchedule answers the delete of a schedule that does not exist.
	errNoSchedule = models.ErrorOf(models.CodeNotFound, "no such schedule")
	// errNoTask answers a request for a task that does not exist.
	errNoTask = models.ErrorOf(models.CodeNotFound, "no such task")
	// errNoSignInYet answers the state of a sign-in that was never started.
	errNoSignInYet = models.ErrorOf(models.CodeNotFound, "no sign-in of this provider was started")
)

// What the Daemon has none of, since the Config of its Harness gives none.
var (
	errNoModels       = models.ErrorOf(models.CodeInvalidArgument, "this Daemon has no models")
	errNoWorkspaces   = models.ErrorOf(models.CodeInvalidArgument, "this Daemon has no named Workspaces")
	errNoRules        = models.ErrorOf(models.CodeInvalidArgument, "this Daemon has no rules")
	errNoProposals    = models.ErrorOf(models.CodeInvalidArgument, "this Daemon has no rule proposals")
	errNoExperimental = models.ErrorOf(models.CodeInvalidArgument, "this Daemon has no experimental features")
)

// What a request asks that cannot be done, or not now.
var (
	// errTrailingData refuses a body that goes on after its JSON value.
	errTrailingData = models.ErrorOf(models.CodeInvalidArgument, "the request body has trailing data")
	// errNoKey refuses a Prompt when no provider is connected.
	errNoKey = models.ErrorOf(models.ErrorCode(contract.CodeNoKey), "no provider has a key")
	// errRememberDisabled refuses /remember while the feature is off.
	errRememberDisabled = models.ErrorOf(models.CodeInvalidArgument, "/remember is disabled; enable experimental.remember first")
	// errRememberNextRun refuses a /remember for a Run that started without the
	// feature, which a Run keeps until it ends.
	errRememberNextRun = models.ErrorOf(models.CodeInvalidArgument, "/remember works from the next run of this conversation; send it again once this run ends")
	// errSaidBy answers a search for a text said by someone other than the
	// person or the Agent.
	errSaidBy = models.ErrorOf(models.CodeInvalidArgument, "a search finds what the person or the Agent said")
	// errOutputRange answers a "from" or a "max" of RouteTaskOutput that is wrong.
	errOutputRange = models.ErrorOf(models.CodeInvalidArgument, "from is a byte offset, and max a number of bytes, 4 or more")
	// errPausedByUser refuses an Agent what would undo a person's pause.
	errPausedByUser = models.ErrorOf(models.CodeInvalidState, "the user paused it, and only the user can resume it")
	// errStoppedByUser refuses the Run that an Agent asks of a Session a person
	// stopped.
	errStoppedByUser = &models.RuntimeError{Code: models.CodeInvalidState, Message: "the user stopped it; wait for the user to resume it", NotRun: true}
	// errLocked refuses a person's message to a helper that takes none.
	errLocked = &models.RuntimeError{Code: models.CodeInvalidState, Message: "it was started locked and takes no messages; it can still be paused and stopped", NotRun: true}
	// errRunInFlight refuses a second Run of a Session that has one in flight
	// in this Daemon. It is a host.ErrBusy that says where the Run is, so
	// whoever brought a message hands it to that Run.
	errRunInFlight = &models.RuntimeError{
		Code: models.CodeBusy, Message: host.ErrBusy.Message, NotRun: true, Retryable: true, Cause: host.ErrBusy,
	}
	// errOlderDaemon refuses a pause that would leave a part of the work going.
	errOlderDaemon = models.ErrorOf(models.CodeInvalidState, "a Daemon of an older version runs a part of this work and cannot pause it")
	// errNotAdmitted stands for a refusal the Runner gave without an error.
	errNotAdmitted = models.ErrorOf(models.CodeInternalInvariant, "the run was not admitted")
	// errHolderAlive signals that a live Instance holds the Session that takeOver
	// was to claim.
	errHolderAlive = models.ErrorOf(host.CodeNotWriter, "another live instance holds the session")
)

// Who stopped a Run that was only reserved, which is refused with it.
var (
	errStoppedAtStart    = stoppedAtStart("the user stopped it before it started")
	errTerminatedAtStart = stoppedAtStart("the agent it works for terminated it before it started")
	errDeletedAtStart    = stoppedAtStart("the session it works for is being deleted")
)

func stoppedAtStart(message string) *models.RuntimeError {
	return &models.RuntimeError{Code: models.CodeInvalidState, Message: message, NotRun: true}
}

// notRun marks err as the refusal of a request of which nothing ran, where the
// place that returns it knows so and the one that made it could not. It reads
// as before, and errors.As finds the mark first. err itself, which its maker
// may return to others, stays as it is.
func notRun(err error) error {
	var marked models.RuntimeError
	switch typed, ok := errors.AsType[*models.RuntimeError](err); {
	case ok && typed.NotRun:
		return err
	case ok:
		marked = *typed
	case isNotFound(err):
		marked.Code, marked.Message = models.CodeNotFound, err.Error()
	case errors.Is(err, context.Canceled):
		marked.Code, marked.Message = models.CodeCanceled, err.Error()
	case errors.Is(err, context.DeadlineExceeded):
		marked.Code, marked.Message = models.CodeDeadlineExceeded, err.Error()
	default:
		// [SECURITY] what has no code may name files of this machine, and is read in the log alone.
		marked.Code, marked.Message = models.CodeInternalInvariant, "the run could not be started"
	}
	marked.NotRun = true
	return notRunError{error: err, marked: &marked}
}

// notRunError is an error of a request of which nothing ran.
type notRunError struct {
	error

	marked *models.RuntimeError
}

func (e notRunError) Unwrap() []error { return []error{e.marked, e.error} }

// What a caller inside the package acts on, and no Client sees as such.
var (
	errPeekGroup = errors.New("harness: the peer is of another collaboration group")
	errPeekPast  = errors.New("harness: the cursor is past the peer's last entry")
	// errSuperseded signals that what waited to be stored of a Session is not to
	// be, since its Record was made anew, or somebody else gave the title.
	errSuperseded = errors.New("harness: pending metadata superseded")
	// errIncompleteSweep stops a sweep that would take the folders of Sessions it
	// did not see for left over.
	errIncompleteSweep = errors.New("harness: too many sessions for a consistent single-page sweep")
)
