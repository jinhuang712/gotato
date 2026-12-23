package compaction

import (
	"context"
	"errors"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

var (
	// ErrNoRecapContext is what a ModelRecap returns when the compaction gave it
	// no Context to build its request from.
	ErrNoRecapContext = models.ErrorOf(models.CodeInvalidArgument, "compaction: ModelRecap needs the Context the next call would send (compaction.WithRecapContext)")

	// ErrNoRecapModel is what a ModelRecap returns, and Compact and the
	// AutoCompactor refuse with, when it names no Model: outside a Runner,
	// which fills it with the Agent's, a ModelRecap must be given one.
	ErrNoRecapModel = models.ErrorOf(models.CodeInvalidArgument, "compaction: ModelRecap has no Model; set ModelRecap.Model, or use it in an Agent run by a Runner")

	// ErrBadPart is what a compaction fails with when a part of its Compactor
	// fails, panics or returns what the frame refuses: a cut outside the
	// stretch, a Segment whose tagged text holds a tag or whose ref names
	// nothing it closed, a merge of fewer than two Segments. The compaction is
	// dropped and the Record is as it was; the Run goes on.
	ErrBadPart = models.ErrorOf(models.CodeExtensionFailure, "compaction: a compaction part failed or broke the rules of the frame")

	// ErrBadRecap is what ModelRecap returns for a reply that is not a Recap.
	ErrBadRecap = models.ErrorOf(models.CodeModelProtocolFailure, "compaction: the reply is not a valid Recap")
	// ErrNoOriginal is what Originals returns for a ref or a Segment number
	// that nothing in the conversation has.
	ErrNoOriginal = errors.New("compaction: nothing in the conversation has that ref")
	// ErrRemoved is what Originals returns for an original that the store has
	// pruned: only what the conversation keeps of it is left.
	ErrRemoved = errors.New("compaction: the original was removed from the store")
)

// causeOf names the code of a failure for what reports it: the code err
// carries, or foreign, the code of whoever was called, when it carries none.
func causeOf(err error, foreign models.ErrorCode) models.ErrorCode {
	if runtime, ok := errors.AsType[*models.RuntimeError](err); ok && runtime != nil {
		return runtime.Code
	}
	var overflow interface{ ContextOverflow() bool }
	switch {
	case errors.As(err, &overflow) && overflow.ContextOverflow():
		return models.CodeContextOverflow
	case errors.Is(err, context.DeadlineExceeded):
		return models.CodeDeadlineExceeded
	case errors.Is(err, context.Canceled):
		return models.CodeCanceled
	}
	return foreign
}

// errorText is the text of err that a client may read: its Message, or what
// it says in public. It is empty when err carries neither, such as a canceled
// ctx or the error of a foreign Recap writer or store.
// [SECURITY] a foreign error can carry a host, a query or a secret that a client must not read.
func errorText(err error) string {
	if runtime, ok := errors.AsType[*models.RuntimeError](err); ok && runtime != nil {
		return runtime.Message
	}
	return core.PublicText(err, "")
}
