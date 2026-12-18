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

// causeOf names the code of a failure for the Event that reports it.
func causeOf(err error) models.ErrorCode {
	var runtime *models.RuntimeError
	switch {
	case errors.As(err, &runtime) && runtime != nil:
		return runtime.Code
	case errors.Is(err, context.DeadlineExceeded):
		return models.CodeDeadlineExceeded
	case errors.Is(err, context.Canceled):
		return models.CodeCanceled
	}
	return models.CodeStoreFailure
}

// errorText is the Message of err, the text a client may read, or empty when
// err carries none: a canceled ctx, or an error of the store, whose text is
// not the client's.
func errorText(err error) string {
	if runtime, ok := errors.AsType[*models.RuntimeError](err); ok && runtime != nil {
		return runtime.Message
	}
	return core.PublicText(err, "")
}
