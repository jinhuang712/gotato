package profile

import (
	"fmt"

	"github.com/jinhuang712/gotato/models"
)

var (
	// ErrNotRegistered is returned for a name no registration answers to.
	ErrNotRegistered = models.ErrorOf(models.CodeInvalidArgument, "profile: not registered")
	// ErrUnknownName matches the error for a model, Tool or ToolSet name the
	// Catalog does not hold.
	ErrUnknownName = models.ErrorOf(models.CodeInvalidArgument, "profile: the Catalog has no such name")
	// ErrWidens matches the error for a TaskSpec that goes beyond its
	// AgentProfile.
	ErrWidens = models.ErrorOf(models.CodeInvalidArgument, "profile: a TaskSpec may only narrow its AgentProfile")
	// ErrNotData is returned when an AgentProfile is encoded as a document
	// and holds Go values (ToolSources, Extensions, a part, a model or a time
	// zone with no name and the like) that a document cannot carry.
	ErrNotData = models.ErrorOf(models.CodeInvalidArgument, "profile: the AgentProfile holds Go values a document cannot carry")
)

// Kinds of the names a Catalog resolves, as unknownNameError.Kind says.
const (
	kindModel   = "model"
	kindTool    = "tool"
	kindToolSet = "toolset"
)

// unknownNameError says a stored definition names something the Catalog does
// not hold. errors.Is(err, ErrUnknownName) matches it, and it is
// invalid_argument.
type unknownNameError struct {
	// Kind is kindModel, kindTool or kindToolSet.
	Kind string
	Name string
}

func (e *unknownNameError) Error() string {
	return fmt.Sprintf("profile: the Catalog has no %s %q", e.Kind, e.Name)
}

// Is matches ErrUnknownName.
func (*unknownNameError) Is(target error) bool { return target == ErrUnknownName }

// Unwrap gives the invalid_argument error that classifies this one.
func (e *unknownNameError) Unwrap() error {
	return models.ErrorOf(models.CodeInvalidArgument, e.Error())
}

// The bounds a TaskSpec narrows, as widenError.Bound names them: the fields of
// its document.
const (
	boundTools      = "tools"
	boundToolSets   = "toolsets"
	boundMaxEffect  = "max_effect"
	boundRunTimeout = "run_timeout"
	boundMaxTokens  = "max_tokens"
)

// widenError says a TaskSpec goes beyond its AgentProfile in one bound.
// errors.Is(err, ErrWidens) matches it, and it is invalid_argument.
type widenError struct {
	// Task is the TaskSpec's name and Profile its AgentProfile's.
	Task    string
	Profile string
	// Bound is the bound that widens, one of the bound constants.
	Bound string
	// Detail says how.
	Detail string
}

func (e *widenError) Error() string {
	return fmt.Sprintf("profile: TaskSpec %q widens AgentProfile %q: %s: %s", e.Task, e.Profile, e.Bound, e.Detail)
}

// Is matches ErrWidens.
func (*widenError) Is(target error) bool { return target == ErrWidens }

// Unwrap gives the invalid_argument error that classifies this one.
func (e *widenError) Unwrap() error { return models.ErrorOf(models.CodeInvalidArgument, e.Error()) }

// invalidf is an invalid_argument error with a message of this package.
func invalidf(format string, args ...any) *models.RuntimeError {
	return models.ErrorOf(models.CodeInvalidArgument, "profile: "+fmt.Sprintf(format, args...))
}
