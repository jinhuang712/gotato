package accounts

import (
	"errors"
	"fmt"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

var (
	// errNoProvider answers a change of a provider that does not exist.
	errNoProvider = models.ErrorOf(models.CodeNotFound, "accounts: no such provider")
	// errNoKey is the error of a model whose provider has no key.
	errNoKey = models.ErrorOf(models.ErrorCode(contract.CodeNoKey), "accounts: no provider has a key")
	// errSignInAgain is the error of a model of the ChatGPT provider whose
	// sign-in can no longer be renewed.
	errSignInAgain = models.ErrorOf(models.ErrorCode(contract.CodeNoKey), "accounts: the ChatGPT sign-in could not be renewed; sign in with ChatGPT again")
	// errNoSignIn refuses a sign-in of a provider that does not sign in.
	errNoSignIn = models.ErrorOf(models.CodeInvalidArgument, "accounts: only the provider chatgpt signs in")

	// errSignInTimedOut ends a sign-in the person did not finish in time.
	errSignInTimedOut = errors.New("accounts: the ChatGPT sign-in was not finished in time")
	// errSignInStopped ends a sign-in that a newer one, or the Daemon's
	// end, stopped.
	errSignInStopped = errors.New("accounts: the ChatGPT sign-in was stopped")
	// errSignInDeclined ends a sign-in the person declined.
	errSignInDeclined = errors.New("accounts: the ChatGPT sign-in was declined")
	// errNoPlanScope ends a sign-in that did not grant the use of the plan.
	errNoPlanScope = errors.New("accounts: the ChatGPT sign-in did not allow the use of the plan; sign in again and allow it")
	// errOtherAccount ends a returning sign-in to another account than the
	// one the client was registered for.
	errOtherAccount = errors.New("accounts: the ChatGPT sign-in is of another account than this client's")
	// errBadIDToken is the error of an ID token that does not pass its checks.
	// Its text says no more, so no token reaches a log.
	errBadIDToken = errors.New("accounts: the ChatGPT ID token is not valid")
)

// renewalFailure is the error of a model of the ChatGPT provider whose token is
// over and could not be renewed, though the sign-in stands.
type renewalFailure struct{ cause error }

// renewalFailed is all that a client reads of a renewalFailure.
const renewalFailed = "accounts: the ChatGPT sign-in could not be renewed for now"

func (e *renewalFailure) Error() string { return renewalFailed + ": " + e.cause.Error() }

func (e *renewalFailure) Unwrap() error { return e.cause }

// Public is the text without its cause.
//
// [SECURITY] the cause can name a host, a proxy or a folder of the person.
func (e *renewalFailure) Public() string { return renewalFailed }

// Retryable says that the same request may succeed later.
//
// [FAILURE-CLASS] the refresh token was not refused, so a later renewal can succeed and nobody needs to sign in again.
func (e *renewalFailure) Retryable() bool { return true }

// invalid refuses a change of the person's, in words that name no key.
func invalid(format string, args ...any) error {
	return models.ErrorOf(models.CodeInvalidArgument, "accounts: "+fmt.Sprintf(format, args...))
}
