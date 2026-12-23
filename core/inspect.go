package core

import (
	"context"

	"github.com/jinhuang712/gotato/models"
)

// ContextInspection is the request a Session's next Turn would send, built
// without calling the Model.
type ContextInspection struct {
	// SourceMessages is the number of committed Messages it was built from.
	SourceMessages int `json:"source_messages"`
	// Context is the built Context, after the ContextTransformer and
	// MessageConverter Extensions.
	Context ModelContext `json:"context"`
	// Request is what the Model would receive, model options included.
	Request models.ModelRequest `json:"request"`
	// PrefixHash is the hash a context_built Event reports for this request.
	PrefixHash string `json:"prefix_hash"`
}

// InspectContext builds the request the Session's next Turn would send for its
// Transcript as committed now, without calling the Model. It runs the code a
// Turn runs: the Tool sources are read again, the ContextBuilder builds the
// Context, the ContextTransformer and MessageConverter Extensions shape it,
// and the request carries the visible Tools and the model options. It runs no
// TurnPreparer and emits no Event. It fails with CodeBusy while a Run is in
// flight.
//
// The snapshot it builds from has no RunID and is Turn 1, as at the start of
// a Run. A ContextTransformer whose output depends on the Run or the Turn, or
// ToolSource that changes during a Run, makes a later Turn differ.
func (a *Session) InspectContext(ctx context.Context) (ContextInspection, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ContextInspection{}, runtimeError(codeForContext(err), "InspectContext", "context ended", err)
	}
	if err := a.admissionError("InspectContext"); err != nil {
		return ContextInspection{}, err
	}
	// Holding the admission token keeps a Run from starting while the
	// Context is built from the Transcript and the Tool registry.
	select {
	case a.life.admission <- struct{}{}:
	default:
		return ContextInspection{}, runtimeError(models.CodeBusy, "InspectContext", "Session is processing a Run", nil)
	}
	defer func() { <-a.life.admission }()
	sourceErr, filterErr := a.refreshTools(ctx)
	if filterErr != nil {
		return ContextInspection{}, asRuntimeError(filterErr)
	}
	if sourceErr != nil {
		return ContextInspection{}, asRuntimeError(sourceErr)
	}
	next, failure := a.assembleTurn(ctx, "", 1)
	if failure != nil {
		return ContextInspection{}, failure
	}
	return ContextInspection{
		SourceMessages: len(next.snapshot.Messages),
		Context:        next.built,
		Request:        next.request,
		PrefixHash:     next.prefix,
	}, nil
}
