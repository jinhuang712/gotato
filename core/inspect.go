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
// a Run. A ContextTransformer whose output depends on the Run or the Turn, or a
// ToolSource that changes during a Run, makes a later Turn differ.
func (s *Session) InspectContext(ctx context.Context) (ContextInspection, error) {
	return s.inspect(ctx, s.history.messages)
}

// requestFor is the Request of InspectContext if the Transcript held messages.
func (s *Session) requestFor(ctx context.Context, messages []models.Message) (models.ModelRequest, error) {
	inspection, err := s.inspect(ctx, func() ([]models.Message, *models.RuntimeError) { return messages, nil })
	return inspection.Request, err
}

// inspect is InspectContext for a Transcript that holds what read returns.
func (s *Session) inspect(ctx context.Context, read func() ([]models.Message, *models.RuntimeError)) (ContextInspection, error) {
	if err := ctx.Err(); err != nil {
		return ContextInspection{}, runtimeError(codeForContext(err), "InspectContext", "context ended", err)
	}
	// Holding the admission token keeps a Run from starting while the
	// Context is built from the Transcript and the Tool registry.
	if err := s.life.take("InspectContext"); err != nil {
		return ContextInspection{}, err
	}
	defer s.life.giveBack()
	if s.tools.hasSources() {
		got, failure := s.tools.askSources(ctx)
		if failure == nil {
			failure = s.tools.show(got)
		}
		if failure != nil {
			return ContextInspection{}, failure
		}
	}
	messages, failure := read()
	if failure != nil {
		return ContextInspection{}, failure
	}
	next, failure := s.assembleTurn(ctx, "", 1, messages)
	if failure != nil {
		return ContextInspection{}, failure
	}
	return ContextInspection{
		SourceMessages: len(next.snapshot.Messages),
		Context:        next.built,
		Request:        next.request,
		PrefixHash:     prefixHash(next.request),
	}, nil
}
