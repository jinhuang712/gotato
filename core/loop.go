package core

import (
	"context"

	"github.com/jinhuang712/gotato/models"
)

// executeRun runs the one canonical Loop. A nil prompt is a Continue: the Run
// appends no user Message and picks up the committed transcript as it stands.
func (s *Session) executeRun(ctx context.Context, prompt *control) (RunResult, error) {
	r := s.begin(ctx)
	r.prompt = prompt
	defer r.leave()
	failure := r.announce()
	s.stage(RunStarted{Header: r.header(), RequestID: s.requestOf(prompt)})
	if failure != nil {
		return r.end(nil, failure)
	}
	return r.end(r.work())
}

// requestOf is the request that asks for a Run with prompt: the one that sent
// the message into the queue of the Run before, or the host's.
func (s *Session) requestOf(prompt *control) string {
	if prompt != nil && prompt.request != "" {
		return prompt.request
	}
	return s.host.requestID
}

// work is what the Run does between its RunStarted and its RunEnded: it commits
// the prompt, if there is one, and runs the Turns. It returns the answer they
// came to, or why there is none.
func (r *run) work() (*answer, *models.RuntimeError) {
	first, failure := r.s.history.len()
	if failure != nil {
		return nil, failure
	}
	r.first = first
	if err := r.s.history.measure(); err != nil {
		return nil, err
	}
	if err := r.commitPrompt(); err != nil {
		return nil, err
	}
	// [DATA-LOSS] the start of the Run and its prompt are stored in one write before a ToolSet is asked, which can take long.
	if err := r.flush(); err != nil {
		return nil, err
	}
	if err := r.prepareToolSets(); err != nil {
		return nil, err
	}
	return r.runTurns()
}

// runTurns runs the Turns of the Run until one settles it or fails. A paused
// Run waits between two of them, after the last one that ended.
func (r *run) runTurns() (*answer, *models.RuntimeError) {
	for {
		if failure := r.holdBoundary(); failure != nil {
			return nil, failure
		}
		if final, failure := r.runTurn(); final != nil || failure != nil {
			return final, failure
		}
	}
}

// runTurn runs one Turn: it builds the request, calls the Model, commits the
// reply and runs the Tool calls it asks for. It returns the answer the Run
// settles on, or the failure that ends it; both are nil when the Run goes on to
// another Turn.
func (r *run) runTurn() (*answer, *models.RuntimeError) {
	if failure := contextFailure(r.ctx, "turn"); failure != nil {
		return nil, failure
	}
	t := r.beginTurn()
	// The Tool surface is refreshed at the Turn boundary so every Tool the
	// Model is shown in this request resolves for the whole Turn.
	if failure := r.refreshTools(); failure != nil {
		return nil, failure
	}
	// A notice that waits goes in now, right before this model call: after
	// the prompt, or after the Tool Results of the last Turn.
	if failure := r.commitQueuedNotices(); failure != nil {
		return nil, failure
	}
	modelErr, failure := t.callModel()
	if failure != nil {
		return nil, failure
	}
	t.text, t.reasoning = replyBytes(t.assistant)
	r.textBytes += t.text
	r.reasoningBytes += t.reasoning
	if modelErr != nil {
		return nil, t.afterModelError(modelErr)
	}
	replyNumber, failure := t.commitReply()
	if failure != nil {
		return nil, failure
	}
	if len(t.assistant.ToolCalls) == 0 {
		return t.endAnswerTurn(replyNumber)
	}
	return t.endToolTurn()
}
