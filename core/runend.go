package core

import (
	"fmt"

	"github.com/jinhuang712/gotato/models"
)

// answer is the reply a Run settles on, with the decision of the TurnStopper
// that stopped it there, if one did.
type answer struct {
	message models.Message
	stopped StopDecision
}

// end ends the Run: with final as its answer, or by failure when it has none.
// It is the one place that does, so a Run has exactly one RunEnded: a step
// returns what happened and never ends the Run itself. When the write that ends
// a settled Run fails, the Record does not say that the Run ended, so the Run
// failed, whatever its reply was.
func (r *run) end(final *answer, failure *models.RuntimeError) (RunResult, error) {
	result := RunResult{RunID: r.id, Status: RunStatusCompleted, Usage: r.usage, Metrics: r.metrics()}
	ended := RunEnded{}
	if failure != nil {
		result.Status, result.Error = statusOf(failure.Code), failure
		ended.Cause, ended.Error = failure.Code, failure.Message
		if r.at != nil {
			r.at.fail(failure, result.Status)
		}
	} else {
		message := final.message.Clone()
		result.FinalMessage = &message
		if final.stopped.Stop {
			ended.StoppedByExtension, ended.StopReason = true, final.stopped.Reason
		}
	}
	ended.Status, ended.Usage = result.Status, result.Usage
	// [LIMITATION] a Run that failed keeps its own failure; a run_ended the Journal refuses too is not reported beside it.
	if writeErr := r.writeEnd(ended); writeErr != nil && failure == nil {
		result.Status, result.Error = RunStatusFailed, writeErr
	}
	return result, asError(result.Error)
}

// statusOf is the status of a Run that did not complete, by the code of the
// failure that ended it. The code is the one thing asked: whoever made the
// failure knew whether a ctx had ended, and a Cause no longer tells it.
func statusOf(code models.ErrorCode) RunStatus {
	switch code {
	case models.CodeCanceled:
		return RunStatusCanceled
	case models.CodeDeadlineExceeded:
		return RunStatusDeadlineExceeded
	}
	return RunStatusFailed
}

// writeEnd stores the Run's last Events, ended among them, which it completes
// with the Run's counts. It is staged even when the Run failed on a write: a
// Journal that has stopped refuses it too, and then nothing was stored, and
// nothing is sent.
func (r *run) writeEnd(ended RunEnded) *models.RuntimeError {
	r.dropPrompt()
	if keeps := r.beginEnd(ended.Status); !keeps {
		r.dropWaiting()
	}
	// The Aborts that did start a write have finished: an abort_requested
	// never follows run_ended.
	r.aborts.Wait()
	if hook := r.s.run.endingHook; hook != nil {
		hook()
	}
	metrics := r.metrics()
	ended.Header = r.header()
	ended.Turns, ended.ToolCalls, ended.ElapsedMS = metrics.Turns, metrics.ToolCalls, metrics.ElapsedMS
	ended.TextBytes, ended.ReasoningBytes = metrics.TextBytes, metrics.ReasoningBytes
	r.s.stage(ended)
	// The caller's ctx may have ended, which is why the Run is ending.
	ctx, cancel := finalContext(r.caller)
	defer cancel()
	return r.s.flush(ctx)
}

// beginEnd marks the Run, which ends with status, as writing its end, and
// reports whether it leaves its queues for the host. From then on no Abort can
// start a write, and no Steer, FollowUp or Interrupt is taken into a queue (see
// sessionRun.takes): what is queued by then is dropped once, and nothing slips in
// behind that.
func (r *run) beginEnd(status RunStatus) (keeps bool) {
	keeps = r.s.host.ownsInbox && (status == RunStatusCompleted || status == RunStatusFailed)
	r.s.run.mu.Lock()
	defer r.s.run.mu.Unlock()
	r.ending, r.keeps = true, keeps
	if keeps {
		r.s.inbox.handOver()
	} else {
		r.s.inbox.end()
	}
	return keeps
}

// fail ends the Turn that a Run is at as cause ends the Run with status.
func (t *turn) fail(cause *models.RuntimeError, status RunStatus) {
	t.closeOpenCalls(cause, status)
	t.end()
}

// closeOpenCalls commits a closing result for every open call of a Turn whose
// Run ends with cause. Every provider refuses a request in which a Tool call
// has no result, so a Transcript left with an open call could never run again.
// The closing results are exempt from the Message and transcript limits,
// because the Run may be ending on one of them. A call keeps Executed true when
// its executor's outcome had already arrived.
func (t *turn) closeOpenCalls(cause *models.RuntimeError, status RunStatus) {
	resultStatus := models.ToolResultStatusFailed
	if status != RunStatusFailed {
		resultStatus = models.ToolResultStatusCanceled
	}
	text := fmt.Sprintf("%s: the Run ended before this call's result was committed", cause.Code)
	for i := len(t.batch.results); i < len(t.batch.calls); i++ {
		result := textResult(t.batch.calls[i].ID, resultStatus, text)
		result.Executed = t.batch.outcomes[i].Executed
		if err := t.run.commitWithin(unbounded, toolResultMessage(result), resultCommitted(resultStatus)); err != nil {
			// [LIMITATION] a Transcript that refuses a closing result leaves this call and those after it open: there is no other place to keep them.
			return
		}
		t.batch.results = append(t.batch.results, result)
	}
}
