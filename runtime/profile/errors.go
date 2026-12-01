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
	// and holds Go values (ToolSources, Extensions, a part and the like) that a
	// document cannot carry.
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
func (e *unknownNameError) Is(target error) bool { return target == ErrUnknownName }

// Unwrap gives the invalid_argument error that classifies this one.
func (e *unknownNameError) Unwrap() error { return invalid(e.Error()) }

// widenError says a TaskSpec goes beyond its AgentProfile in one bound.
// errors.Is(err, ErrWidens) matches it, and it is invalid_argument.
type widenError struct {
	// Task is the TaskSpec's name and Profile its AgentProfile's.
	Task    string
	Profile string
	// Bound is the bound that widens: "tools", "toolsets", "max_effect",
	// "run_timeout" or "max_tokens".
	Bound string
	// Detail says how.
	Detail string
}

func (e *widenError) Error() string {
	return fmt.Sprintf("profile: TaskSpec %q widens AgentProfile %q: %s: %s", e.Task, e.Profile, e.Bound, e.Detail)
}

// Is matches ErrWidens.
func (e *widenError) Is(target error) bool { return target == ErrWidens }

// Unwrap gives the invalid_argument error that classifies this one.
func (e *widenError) Unwrap() error { return invalid(e.Error()) }

// notRegistered is ErrNotRegistered with the kind and the name.
func notRegistered(kind, name string) error {
	return fmt.Errorf("%w: %s %q", ErrNotRegistered, kind, name)
}
