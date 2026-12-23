package host

import (
	"context"
	"errors"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// detach ends a settled Run's live Session: the messages it left in its
// queues are taken in the same step that stops delivering to it, and a Run
// follows with them unless something ends the work they were meant for. It
// then closes the live Session and lets the Run's stream finish before the
// save.
func (st *runState) detach(runCtx context.Context, live *core.Session) {
	r, handle := st.r, st.handle
	call(r.hooks.beforeDetach)
	// A notice from a service the Run left waits for the next Run, even
	// when the Run was stopped, since it asks for no work: its
	// notice_queued is in the Record, and the next Run queues it again.
	// Gotato's own notices, such as time_away, mattered only at the time.
	notices := handle.detachLive(func(left []core.Queued) bool {
		why := st.dropReason(runCtx)
		if why != "" {
			dropQueued(live, left, why)
			return false
		}
		return true
	})
	for _, notice := range notices {
		if notice.Message.Notice != nil && notice.Message.Notice.Source == models.NoticeSourceGotato {
			dropQueued(live, []core.Queued{notice}, core.DropWhyRunEnded)
		}
	}
	_ = live.Close(context.Background())
	// End is idempotent: here it lets the stream finish before the save, and
	// serve's deferred call covers the returns that never get this far.
	st.stream.end()
}

// dropReason says why the messages a settled Run left must not start another
// Run; empty means they may.
func (st *runState) dropReason(runCtx context.Context) core.DropWhy {
	switch {
	case st.held == nil:
		return core.DropWhyRunEnded
	case st.held.writer.Failed() != nil:
		return core.DropWhyWriterFailed
	case st.r.Draining():
		return core.DropWhyDraining
	case st.handle.isStopped() || runCtx.Err() != nil:
		return core.DropWhyRunEnded
	}
	return ""
}

// persist saves the settled Session and gives it back, even when the Run was
// canceled, and reports the save. When only the release failed, every fact of
// the Run is stored, so the Run keeps its status; the Events that the release
// publishes tell the operator. A failed write of the Run is added to its error.
func (st *runState) persist(runCtx context.Context, result *core.RunResult) {
	held := st.held
	if held == nil {
		return
	}
	wroteAll := held.writer.Failed() == nil
	saveErr := held.release(runCtx)
	st.r.notice(savedEvent(st.sessionID, result.RunID, st.s.Len(), held.writer.Stats().Since(held.before), saveErr), st.spec.Name)
	if !wroteAll {
		st.addSaveFailure(result, saveErr)
	}
}

// addSaveFailure adds the failed save saveErr of a Run whose earlier write
// failed too to the Run's error, and to its result.
func (st *runState) addSaveFailure(result *core.RunResult, saveErr error) {
	// An earlier write of the Run failed, and the Writer refuses the release too:
	// keep the Run error and add the persistence failure so callers can observe
	// both (errors.Is still matches each).
	saveFailure, ok := errors.AsType[*models.RuntimeError](saveErr)
	if !ok {
		saveFailure = foreignError(models.CodeStoreFailure, "host: the Run could not be saved", saveErr)
		saveErr = saveFailure
	}
	// completed never carries an error. The Run's own writes settle it as
	// failed, so this only guards the rule.
	if result.Status == core.RunStatusCompleted {
		result.Status = core.RunStatusFailed
		result.Error = saveFailure
	}
	persistErr := error(notPersisted{saveErr})
	if st.runErr == nil {
		st.runErr = persistErr
	} else {
		st.runErr = errors.Join(st.runErr, persistErr)
	}
}

// respond builds the Run's response from its settled result.
func (st *runState) respond(auto *compaction.AutoCompactor, result core.RunResult) {
	s, runErr := st.s, st.runErr
	out := RunResponse{
		SessionID: s.ID(),
		Agent:     st.spec.Name,
		Model:     st.spec.ModelName,
		Result:    result,
		Compacted: compacted(auto),
		Messages:  s.Len(),
		Events:    len(s.Events()),
	}
	if st.held != nil {
		out.RecordEpoch = s.RecordEpoch()
	}
	if st.request.SkipSave {
		// The Run stored nothing: its Events are those of its own stream,
		// numbered from 1, so the last number counts them.
		out.Events = int(feedLast(st.feed.Feed))
	}
	if result.FinalMessage != nil {
		out.FinalText = models.TextOf(*result.FinalMessage)
	}
	if runErr != nil && out.Result.Error == nil {
		if runtimeErr, ok := errors.AsType[*models.RuntimeError](runErr); ok {
			out.Result.Error = runtimeErr
		} else {
			out.Result.Error = foreignError(models.CodeInternalInvariant, "host: the Run failed", runErr)
		}
		if out.Result.Status == "" {
			out.Result.Status = statusOf(out.Result.Error.Code)
		}
	}
	st.out = out
}

// noteFailure publishes the Instance Event for a write of rec that failed: a
// session_fenced when another Instance holds the Claim, and a
// store_write_failed for any other store failure. A write refused because this
// Instance's Liveness row lapsed is reported by liveness_lapsed instead.
func (r *Runner) noteFailure(err error, rec *record.Record) {
	header := core.NewHeader(models.SessionID(rec.ID()), "", 0)
	switch {
	case lapsed(err):
	case errors.Is(err, store.ErrConflict):
		r.notice(SessionFenced{Header: header, Instance: r.id(), Position: rec.Head() + 1}, agentName(rec))
	case models.IsCode(err, models.CodeStoreFailure):
		r.notice(StoreWriteFailed{Header: header, Code: models.CodeStoreFailure}, agentName(rec))
	}
}

// foreignError builds the RuntimeError of a failure whose text the host did
// not write (a Store's error, say). Message reaches HTTP clients, so it is the
// text of a core.PublicError that err is or wraps, else the fixed fallback;
// err itself stays on the Cause for logs.
// [SECURITY] a Store's or Model's error can carry a DSN, a path or a secret, and Message reaches HTTP clients.
func foreignError(code models.ErrorCode, fallback string, err error) *models.RuntimeError {
	e := models.ErrorOf(code, core.PublicText(err, fallback))
	e.Cause = err
	return e
}

// canceledResponse reports a Run canceled before its live Session was built as a
// settled canceled Run.
func canceledResponse(sessionID, agent string, err error) RunResponse {
	code, message := models.CodeCanceled, "host: the Run was canceled before it started"
	if errors.Is(err, context.DeadlineExceeded) {
		code, message = models.CodeDeadlineExceeded, "host: the Run timed out before it started"
	}
	return RunResponse{
		SessionID: sessionID,
		Agent:     agent,
		Result:    core.RunResult{Status: statusOf(code), Error: foreignError(code, message, err)},
	}
}

func compacted(auto *compaction.AutoCompactor) bool {
	_, runs := auto.Last()
	return runs > 0
}
