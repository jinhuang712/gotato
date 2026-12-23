package host

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// runState is what one Run shares between its phases: the Session it works on,
// what it holds of it, and the outcome it builds.
//
// A phase takes the Run's own context, runCtx, which Stop and Drain cancel, so a
// stalled store call does not outlive them; one that also waits on the caller
// takes both.
type runState struct {
	r       *Runner
	request RunRequest
	stream  *runStream
	handle  *runHandle
	// follow is what a Run that follows another takes from it, nil once its
	// live Session has it or it was reported dropped.
	follow *followOn

	sessionID string
	s         *record.Record
	// held is the Session's claim, nil until there is one and for a Run that is
	// not saved.
	held *claimed
	// feed is the Feed of the Record, or the Run's own when it is not saved.
	feed  *feedUse
	track *tracker
	// spec is the AgentProfile the Run runs, set once it is known. A Run that
	// builds a new Session knows it from the start.
	spec *profile.AgentProfile

	out    RunResponse
	runErr error
}

// newRun is the state of one admitted Run of request, before it is served.
func (r *Runner) newRun(request RunRequest, stream *runStream, handle *runHandle, follow *followOn) *runState {
	return &runState{r: r, request: request, stream: stream, handle: handle, follow: follow, track: &tracker{}, sessionID: request.SessionID}
}

// writer is the Session's Writer, nil for a Run that is not saved.
func (st *runState) writer() *store.Writer {
	if st.held == nil {
		return nil
	}
	return st.held.writer
}

// serve runs one admitted Run.
func (r *Runner) serve(ctx, runCtx context.Context, st *runState) (RunResponse, error) {
	// The Run's stream ends with the Run: what is queued is still delivered.
	defer st.stream.end()
	defer st.leaveFeed()
	if st.sessionID == "" {
		if err := st.makeSession(ctx, runCtx); err != nil {
			return RunResponse{}, err
		}
		// A newly created Session has a generated ID; retarget the handle so
		// AbortSession can find it for the rest of the Run.
		st.sessionID = st.s.ID()
		r.retargetHandle(st.handle, st.sessionID)
	}
	err := r.sessionLock(runCtx, st.sessionID, st.queue(), func() error {
		return st.serveLocked(ctx, runCtx)
	})
	if err != nil {
		return st.endUnstarted(runCtx, err)
	}
	return st.out, st.runErr
}

// queue is the queue policy the Run takes the Session lock under.
func (st *runState) queue() QueuePolicy {
	// A Run that follows another waits for the Session whatever the busy policy.
	if st.follow != nil || st.handle.wait {
		return QueuePolicyWait
	}
	return st.r.bounds.Queue
}

// leaveFeed gives back the Feed of the Run, when it got that far.
func (st *runState) leaveFeed() {
	if st.feed != nil {
		st.feed.done()
	}
}

// endUnstarted ends a Run that failed under, or while it waited for, the
// Session's lock, and reports a canceled wait as a settled canceled Run.
func (st *runState) endUnstarted(runCtx context.Context, err error) (RunResponse, error) {
	err = st.abandon(runCtx, err)
	// [CONTRACT] a Run canceled before it started settles as a canceled Run, and not as a bare error.
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return canceledResponse(st.sessionID, st.request.Agent, err), err
	}
	return RunResponse{}, err
}

// serveLocked is the part of a Run that holds the Session lock: open the
// Session, build the live Session, prompt it, then save and report.
func (st *runState) serveLocked(ctx, runCtx context.Context) error {
	live, auto, err := st.start(ctx, runCtx)
	if err != nil {
		return st.abandon(runCtx, err)
	}
	var result core.RunResult
	result, st.runErr = st.promptWithDeadline(ctx, live)
	st.handle.markSettled()
	st.dropUntakenFollow(live, result)
	st.detach(runCtx, live)
	call(st.r.hooks.beforeRelease)
	st.persist(runCtx, &result)
	st.respond(auto, result)
	return nil
}

// abandon gives back what a Run that cannot start for err holds, and returns
// err. A Session that was created for the Run is removed again, so that it does
// not leave an empty one behind; when that fails too, both are reported. A
// second call does nothing.
func (st *runState) abandon(runCtx context.Context, err error) error {
	st.dropFollow(runCtx)
	if st.held == nil {
		return err
	}
	if st.request.SessionID == "" {
		// [DATA-LOSS] the caller may be gone, and the Session of its Run would stay for good.
		deleteCtx, cancel := persistContext(runCtx)
		defer cancel()
		if deleteErr := st.held.delete(deleteCtx); deleteErr != nil {
			err = errors.Join(err, fmt.Errorf("host: cleanup of session %s failed: %w", st.sessionID, deleteErr))
		}
	}
	// The release reports itself when it fails.
	_ = st.held.release(runCtx)
	return err
}

// start opens the Session, finds the Run's Agent, applies the request's Update
// and builds the live Session.
func (st *runState) start(ctx, runCtx context.Context) (*core.Session, *compaction.AutoCompactor, error) {
	if err := st.openSession(ctx, runCtx); err != nil {
		return nil, nil, err
	}
	if err := st.resolveAgent(runCtx); err != nil {
		return nil, nil, err
	}
	st.applyUpdate()
	return st.startRun(ctx, runCtx)
}

// startRun builds the live Session, queues the notices and follow-on messages
// that wait for it, and makes the handle reach it. The build, with the
// resolution of the Agent's ToolSources, runs under runCtx, so a
// Stop or Drain that arrives before the handle reaches the live Session
// cancels it. The live Session resolves ToolSets after admission.
func (st *runState) startRun(ctx, runCtx context.Context) (*core.Session, *compaction.AutoCompactor, error) {
	r, handle := st.r, st.handle
	onRunStart := withRunStart(func(runID models.RunID) {
		st.track.set(runID)
		handle.attachRunID(runID)
		if handle.paused() && r.closed.Load() {
			// [LIVENESS] Close looks for paused Runs once, and may have done so before this one held its keys.
			handle.stop()
		}
		handle.abortIfStopped()
	})
	live, auto, err := r.buildSession(runCtx, *st.spec, st.s, buildConfig{writer: st.writer()}, onRunStart, withFeed(st.feed.Feed), withQueueHandoff(), withRequestID(st.request.RequestID), withDeferToolSets())
	if err != nil {
		return nil, nil, err
	}
	st.queueWaiting(ctx, live)
	st.stream.start()
	// From here a stop aborts the Run inside the live Session, so Prompt
	// still returns the settled (canceled) result. Prompt waits on the
	// caller's context, not runCtx: a stop that canceled runCtx while the
	// Session was loading reaches the Run through abortIfStopped instead.
	handle.attachAbort(live.Abort)
	handle.attachLive(live)
	return live, auto, nil
}

// queueWaiting queues in the live Session what waits for it: the notice of
// a long absence, the notices that wait in the Record and the messages that
// followed the first one.
func (st *runState) queueWaiting(ctx context.Context, live *core.Session) {
	r, s, follow := st.r, st.s, st.follow
	// The notices that wait in the Record are read before this Run queues
	// any of its own.
	kept := s.PendingNotices()
	if follow == nil && !st.request.Continue {
		// A message that starts a Run after a long absence is followed by
		// a notice with the time.
		r.queueTimeAway(ctx, *st.spec, s, live)
	}
	requeueNotices(live, kept)
	if follow != nil {
		// The messages that waited behind the first one wait in this Run's
		// queues, in order, before anything new can reach them.
		requeueOrDrop(live, follow.rest)
	}
}

// requeueNotices queues the notices kept in the Record in the live Session, and
// drops those its queue has no room for. They were queued and not committed, by
// an earlier Run or by a call between Runs, on this Instance or another, and go
// in after this Run's prompt. The Record is where they wait.
func requeueNotices(live *core.Session, kept []core.PendingNotice) {
	queued := make([]core.Queued, len(kept))
	for i, notice := range kept {
		queued[i] = notice.Queued()
	}
	requeueOrDrop(live, queued)
}

// requeueOrDrop puts messages into the queues of the live Session, in order, and
// reports dropped those that do not fit.
func requeueOrDrop(live *core.Session, queued []core.Queued) {
	if rest := requeue(live, queued); len(rest) > 0 {
		dropQueued(live, rest, core.DropWhyQueueFull)
	}
}

// promptWithDeadline runs the Run's prompt, or its continuation, on the live
// Session under the Run's deadline: the request's Timeout, else the Agent's
// RunTimeout. The caller's own deadline on ctx overrides it when it is
// shorter, as any child context's does.
func (st *runState) promptWithDeadline(ctx context.Context, live *core.Session) (core.RunResult, error) {
	runDeadline := st.request.Timeout
	if runDeadline == 0 {
		runDeadline = st.spec.RunTimeout
	}
	if runDeadline == 0 {
		runDeadline = profile.DefaultRunTimeout
	}
	promptCtx := ctx
	if runDeadline > 0 {
		var cancelDeadline context.CancelFunc
		promptCtx, cancelDeadline = context.WithTimeout(ctx, runDeadline)
		defer cancelDeadline()
	}
	switch {
	case st.request.Continue:
		return live.Continue(promptCtx)
	case st.follow != nil:
		return promptQueued(promptCtx, live, st.follow.first)
	default:
		return live.Prompt(promptCtx, models.UserMessage(st.request.Prompt))
	}
}

// dropUntakenFollow reports the first message of a following Run as dropped
// when the Run ended without committing it as its prompt (it failed before
// that, as a Session at its message limit does): its message_queued is in the
// Record, and no one else would close it.
// [DATA-LOSS] a message reported queued must end committed or dropped, and the Run that never committed it does not drop it.
func (st *runState) dropUntakenFollow(live *core.Session, result core.RunResult) {
	if st.follow == nil || (st.runErr == nil && result.Status == core.RunStatusCompleted) {
		return
	}
	first := st.follow.first
	if slices.ContainsFunc(live.Transcript().Messages(), func(m models.Message) bool { return m.ID == first.Message.ID }) {
		return
	}
	dropQueued(live, []core.Queued{first}, core.DropWhyRunFailed)
}

// dropFollow reports the messages a following Run was to take as dropped, with
// why run_failed, when the Run failed before its live Session took them; from
// then on the Session owns them and its own drops apply. The Events go in the
// Record when the Run opened it and can still write, and then reach its
// subscribers. When nothing can be written, such as a store that fails to open
// the Session or a Session deleted meanwhile, they go to the Instance's stream
// alone: the drop is not stored.
func (st *runState) dropFollow(runCtx context.Context) {
	if st.follow == nil {
		return
	}
	events := st.follow.dropped(models.SessionID(st.sessionID), core.DropWhyRunFailed)
	st.follow = nil
	if st.held != nil {
		if _, err := st.held.writer.Write(runCtx, events); err == nil {
			return
		}
	}
	for _, event := range events {
		st.r.notice(event, st.request.Agent)
	}
}
