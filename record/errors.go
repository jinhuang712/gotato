package record

import (
	"context"
	"errors"

	"github.com/jinhuang712/gotato/models"
)

var (
	// ErrNotFound is what a read of a Record's log returns for an unknown or
	// deleted Record ID (EntryLog), and what a store returns for the same, and
	// for an Append to a Record that was deleted and created again.
	ErrNotFound = models.ErrorOf(models.CodeNotFound, "record: not found")

	// ErrNoRecapContext is what a ModelRecap returns when the compaction gave it
	// no Context to build its request from.
	ErrNoRecapContext = models.ErrorOf(models.CodeInvalidArgument, "record: ModelRecap needs the Context the next call would send (record.WithRecapContext)")

	// ErrNoRecapModel is what a ModelRecap returns, and Compact and the
	// AutoCompactor refuse with, when it names no Model: outside a Runner,
	// which fills it with the Agent's, a ModelRecap must be given one.
	ErrNoRecapModel = models.ErrorOf(models.CodeInvalidArgument, "record: ModelRecap has no Model; set ModelRecap.Model, or use it in an Agent run by a Runner")

	// ErrBadPart is what a compaction fails with when a part of its Compactor
	// fails, panics or returns what the frame refuses: a cut outside the
	// stretch, a Segment whose tagged text holds a tag or whose ref names
	// nothing it closed, a merge of fewer than two Segments. The compaction is
	// dropped and the Record is as it was; the Run goes on.
	ErrBadPart = models.ErrorOf(models.CodeExtensionFailure, "record: a compaction part failed or broke the rules of the frame")

	// ErrBadRecap is what ModelRecap returns for a reply that is not a Recap.
	ErrBadRecap = models.ErrorOf(models.CodeModelProtocolFailure, "record: the reply is not a valid Recap")
	// ErrNoOriginal is what Originals returns for a ref or a Segment number
	// that nothing in the conversation has.
	ErrNoOriginal = errors.New("record: nothing in the conversation has that ref")
	// ErrRemoved is what Originals returns for an original that the store has
	// pruned: only what the conversation keeps of it is left.
	ErrRemoved = errors.New("record: the original was removed from the store")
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
