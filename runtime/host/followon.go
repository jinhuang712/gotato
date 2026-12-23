package host

import (
	"context"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// followOn is a Run that follows another with the messages it left: the first
// is the new Run's prompt, with the ID it was queued under, and the rest wait
// in its queues, in order. The keys that still held the settled Run wait on the
// handle (runHandle.nextPause).
type followOn struct {
	first core.Queued
	rest  []core.Queued
}

// dropped is the message_dropped Event of each message the Run was to take,
// with why.
func (f *followOn) dropped(session models.SessionID, why core.DropWhy) []core.Event {
	events := make([]core.Event, 0, 1+len(f.rest))
	for _, m := range append([]core.Queued{f.first}, f.rest...) {
		events = append(events, core.MessageDropped{Header: core.NewHeader(session, "", 0), MessageID: m.Message.ID, Source: m.Source, Why: why})
	}
	return events
}

// followOn runs the Runs that follow a settled one, one after the other, while
// messages are left to run, and then ends the admitted Run. It is called on
// the goroutine of the Run that left them, whose caller has its own result
// already: the following Runs are seen in the Session's stream, in the
// Instance's stream and in the Record, not in a return value. They hold the
// Session lock like a Run that waits for it, so the one-Run-per-Session rule
// holds, and they count as the admitted Run until the last one ends, so a
// drain waits for them.
func (r *Runner) followOn(ctx context.Context, handle *runHandle, next []core.Queued, release func()) {
	// The caller's context ends with its request; the following Runs outlive
	// it, and stop through the handle as any Run does.
	// [LIVENESS] the following Runs outlive the request that started the first, and stop through the handle.
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	r.rearm(handle, cancel)
	go func() {
		defer release()
		defer r.unregisterHandle(handle)
		defer cancel()
		for len(next) > 0 {
			first := next[0]
			// The messages came after the Run's own request, so its Timeout
			// and Agent override are not theirs: the Agent's RunTimeout bounds
			// the Run, and its Agent is the one the Record names.
			request := RunRequest{SessionID: handle.sessionID, Prompt: models.TextOf(first.Message)}
			// The result needs no caller: the following Run is seen in its Events and in the Record.
			st := &runState{r: r, request: request, handle: handle, follow: &followOn{first: first, rest: next[1:]}, queue: QueuePolicyWait, sessionID: handle.sessionID}
			_, _ = st.serve(runCtx, runCtx)
			next = handle.takeNext()
			if len(next) > 0 {
				r.rearm(handle, cancel)
			}
		}
	}()
}

// rearm makes the handle the admitted Run's again for the Run that follows: no
// RunID yet, not begun and no way to stop it yet, and the stop of the settled Run cleared.
func (r *Runner) rearm(handle *runHandle, cancel context.CancelFunc) {
	handle.mu.Lock()
	handle.rearmLocked(cancel)
	handle.begun = newLatch()
	handle.mu.Unlock()
}
