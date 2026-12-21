package accounts

import (
	"errors"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

var (
	// ErrInvalid is the error of a change the writers refuse: a variable
	// that is not a name, a key that is not one line, a model no provider
	// has.
	ErrInvalid = errors.New("provider: the change is not valid")

	// errNoProvider answers a change of a provider that does not exist.
	errNoProvider = models.ErrorOf(models.CodeNotFound, "harness: no such provider")
	// errNoKey is the error of a model whose provider has no key.
	errNoKey = models.ErrorOf(models.ErrorCode(contract.CodeNoKey), "harness: no provider has a key")
	// errSignInAgain is the error of a model of the ChatGPT provider whose
	// sign-in could not be renewed.
	errSignInAgain = models.ErrorOf(models.ErrorCode(contract.CodeNoKey), "harness: the ChatGPT sign-in could not be renewed; sign in with ChatGPT again")
	// errNoSignIn refuses a sign-in of a provider that does not sign in.
	errNoSignIn = models.ErrorOf(models.CodeInvalidArgument, "harness: only the provider chatgpt signs in")
	// errNoDir refuses a change or sign-in when no configuration directory
	// would keep it.
	errNoDir = models.ErrorOf(models.CodeInvalidArgument, "harness: the Daemon has no configuration directory")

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
)
