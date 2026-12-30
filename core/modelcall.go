package core

import (
	"context"

	"github.com/jinhuang712/gotato/models"
)

// callModel builds the Turn's request from the Transcript, calls the Model and
// keeps its reply in the Turn. The Model is called once, and once more when it
// refuses the request as too long before any output and a TurnPreparer shortened
// it. modelErr is the Model's own error; a non-nil failure is one of the Run.
func (t *turn) callModel() (modelErr, failure *models.RuntimeError) {
	if failure := t.build(); failure != nil {
		return nil, failure
	}
	// A paused Run waits before the preparation, which may act, and again
	// before the call, when the pause came during the preparation.
	if failure := t.holdCall(); failure != nil {
		return nil, failure
	}
	if _, failure := t.prepare(nil); failure != nil {
		return nil, failure
	}
	if failure := t.holdCall(); failure != nil {
		return nil, failure
	}
	modelErr, failure = t.callOnce(nil)
	// A refusal before any output is the one failure a shorter request
	// can mend, once per Turn.
	if failure != nil || !t.refusedBeforeOutput(modelErr) {
		return modelErr, failure
	}
	return t.retryRefusedCall(modelErr)
}

// retryRefusedCall gives TurnPreparers one chance to shorten a request refused
// as too long before any output, and calls the Model again if they changed it.
func (t *turn) retryRefusedCall(refused *models.RuntimeError) (modelErr, failure *models.RuntimeError) {
	// [DATA-LOSS] a Run that waits here takes no message yet: with no retry to read it, the Run would end with it unanswered.
	held, failure := t.run.hold()
	if failure != nil {
		return nil, failure
	}
	changed, failure := t.prepare(refused)
	if failure != nil {
		return nil, failure
	}
	if !changed {
		// Nothing shortened the request: the refusal stands.
		return refused, nil
	}
	if held {
		// The messages that came while the Run waited go into the request now,
		// once it waits no more.
		if _, failure := t.run.hold(); failure != nil {
			return nil, failure
		}
		if failure := t.takeAndBuild(); failure != nil {
			return nil, failure
		}
	}
	if failure := t.holdCall(); failure != nil {
		return nil, failure
	}
	return t.callOnce(refused)
}

// refusedBeforeOutput reports whether modelErr refused the request as too long
// before the reply had any output.
func (t *turn) refusedBeforeOutput(modelErr *models.RuntimeError) bool {
	return modelErr != nil && modelErr.Code == models.CodeContextOverflow &&
		len(t.assistant.Parts) == 0 && len(t.assistant.ToolCalls) == 0
}

// prepare gives the TurnPreparers their chance before a model call, with the
// refusal of the last call if any. When one rewrote the Transcript, it builds
// the request again and reports changed.
func (t *turn) prepare(refused *models.RuntimeError) (changed bool, failure *models.RuntimeError) {
	r := t.run
	changed, failure = r.s.def.extensions.prepareTurn(r.ctx, PendingTurn{
		SessionID:  r.s.def.id,
		RunID:      r.id,
		Turn:       r.turn,
		Transcript: r.s.history.transcript,
		RunStart:   r.first,
		Request:    t.request.request,
		RequestFor: func(ctx context.Context, messages []models.Message) (models.ModelRequest, error) {
			built, failure := r.s.assembleTurn(ctx, r.id, r.turn, messages)
			return built.request, asError(failure)
		},
		Overflow: refused != nil,
		Refusal:  asError(refused),
		Flush:    func(ctx context.Context) error { return asError(r.s.flush(ctx)) },
	})
	if failure != nil || !changed {
		return false, failure
	}
	if failure := r.s.history.measure(); failure != nil {
		return false, failure
	}
	// Commit any notices queued by a TurnPreparer (for example segment_closed
	// right after compaction) before rebuilding the Turn's request.
	if failure := r.commitQueuedNotices(); failure != nil {
		return false, failure
	}
	if failure := r.refreshTools(); failure != nil {
		return false, failure
	}
	return true, t.build()
}

// build makes the request of the Turn from the Transcript as it stands.
func (t *turn) build() (failure *models.RuntimeError) {
	r := t.run
	messages, failure := r.s.history.messages()
	if failure == nil {
		t.request, failure = r.s.assembleTurn(r.ctx, r.id, r.turn, messages)
	}
	return failure
}

// takeAndBuild commits the messages that wait, and builds the request again
// with them.
func (t *turn) takeAndBuild() *models.RuntimeError {
	if failure := t.run.boundary(); failure != nil {
		return failure
	}
	return t.build()
}

// holdCall stops a paused Run once the request of a model call is built, and
// builds the request again with the messages it took when it went on.
func (t *turn) holdCall() *models.RuntimeError {
	for {
		held, failure := t.run.hold()
		if failure != nil || !held {
			return failure
		}
		if failure := t.takeAndBuild(); failure != nil {
			return failure
		}
	}
}

// callOnce writes the model call of the Turn's request and calls the Model
// once: the caller has passed the pause (holdCall). The retries and the backoff
// of the Model are inside that one call. refused is the refusal this call
// retries, if any. The results are those of callModel.
func (t *turn) callOnce(refused *models.RuntimeError) (modelErr, failure *models.RuntimeError) {
	r := t.run
	if refused != nil {
		// [CONTRACT] the refusal is stored with the call that retries it: the provider's error stays visible, and no retry is recorded that is not made.
		r.s.stage(ModelRetried{Header: r.header(), Attempt: 1, Error: refused.Message})
	}
	// The model call is written before the Model is called, so a writer
	// that can no longer write stops here, and the store's time stays out
	// of the model's.
	id := newMessageID()
	r.s.stage(t.request.contextBuilt(r.header(), r.prefix.of(t.request.request)), ReplyStarted{Header: r.header(), MessageID: id})
	if err := r.flush(); err != nil {
		return nil, err
	}
	t.assistant, modelErr = t.readAssistant(id)
	t.used(t.assistant.Usage)
	return modelErr, nil
}
