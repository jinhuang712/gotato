package host

import "context"

// followOn runs the Runs that follow a settled one, one after the other, while
// messages are left to run, and then ends the admitted Run. It is called on
// the goroutine of the Run that left them, whose caller has its own result
// already: the following Runs are seen in the Session's stream, in the
// Instance's stream and in the Record, not in a return value. They hold the
// Session lock like a Run that waits for it, so the one-Run-per-Session rule
// holds, and they count as the admitted Run until the last one ends, so a
// drain waits for them.
func (r *Runner) followOn(ctx context.Context, handle *runHandle, release func()) {
	// [LIVENESS] the following Runs outlive the request that started the first, and stop through the handle.
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	handle.follow(cancel)
	go func() {
		defer release()
		defer r.unregisterHandle(handle)
		defer cancel()
		for follows := true; follows; {
			// The messages came after the Run's own request, so its Timeout
			// and Agent override are not theirs: the Agent's RunTimeout bounds
			// the Run, and its Agent is the one the Record names.
			request := RunRequest{SessionID: handle.sessionID}
			// The result needs no caller: the following Run is seen in its Events and in the Record.
			st := &runState{r: r, request: request, handle: handle, follows: true, queue: QueuePolicyWait, sessionID: handle.sessionID}
			_, _ = st.serve(runCtx, runCtx)
			if follows = st.leaves; follows {
				handle.follow(cancel)
			}
		}
	}()
}
