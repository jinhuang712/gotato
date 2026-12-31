package host

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// RunRequest is one unit of work.
type RunRequest struct {
	// SessionID names the Session. Empty creates a new Session.
	SessionID string
	// Agent selects the AgentProfile for a new Session; an existing Session
	// keeps the one it was created with unless Agent is set (a Session opened
	// for a TaskSpec keeps its own: it cannot be changed). Empty means the
	// Session's, else Config.DefaultAgent.
	Agent string
	// Task names a registered TaskSpec (profile.Registry). The Run opens a NEW
	// Session of the TaskSpec's AgentProfile, narrowed as the TaskSpec says,
	// with the TaskSpec's Background after the instruction, and the Record
	// keeps the TaskSpec as it was, so every Instance rebuilds the Session the
	// same after the registered one changes. It takes no SessionID and no Agent,
	// and excludes TaskSpec. CreateSession opens the same Session without a Run.
	Task string
	// TaskSpec is a TaskSpec the request carries, run as Task is. It excludes
	// Task. It must only narrow its AgentProfile (profile.Registry.Narrowed).
	TaskSpec *profile.TaskSpec
	// Prompt is the user input. It is required unless Continue is set.
	Prompt string
	// PromptMetadata is what you keep with the Prompt, such as who sent it. The
	// Record and the Events hold it as the Metadata of the prompt's Part, and
	// the model never reads it. A key under ReservedPrefix fails the request
	// with ErrReservedKey.
	PromptMetadata map[string]string
	// Continue resumes the loop of a Session without a new Message. It takes
	// no Prompt: a request with both is refused as invalid_argument, since the
	// Prompt would otherwise be dropped without a word.
	Continue bool
	// Metadata is applied to a new Session. A key under ReservedPrefix fails
	// the request with ErrReservedKey before anything is written.
	Metadata map[string]string
	// Update sets metadata on the Session before the Run, under its Claim,
	// as the Run's first write. An empty value deletes a key. A key under
	// ReservedPrefix fails the request with ErrReservedKey before anything is
	// written: the AgentProfile changes by Agent, not by Update.
	Update map[string]string
	// SkipSave runs without persisting the Session: a new Session lives only
	// for this Run, and a changed existing Session, Update included, is left
	// as it was.
	SkipSave bool
	// Timeout bounds this Run; the Run settles as deadline_exceeded. Zero
	// keeps the AgentProfile's RunTimeout; a negative value is refused as
	// invalid_argument (only a profile's RunTimeout may say "no deadline"). It is
	// the caller's bound for this request only: a Run that follows with the
	// messages this one left keeps the profile's RunTimeout.
	Timeout time.Duration
	// RequestID is the caller's own identifier of this request, such as one
	// it keeps for its retries. It is recorded in the Record, in the Run's
	// run_started Event (and so in its RunInfo), and echoed in
	// RunResponse.RequestID. Gotato does not deduplicate: a request sent again
	// with the same RequestID runs again, and the caller finds the earlier one
	// by reading the Record. It is for observing a request, not yet for
	// retrying it safely.
	RequestID string
}

// RunResponse is the outcome of one Run plus the Session state it left.
type RunResponse struct {
	// RequestID echoes RunRequest.RequestID, set when the Run was admitted.
	RequestID string         `json:"request_id,omitempty"`
	SessionID string         `json:"session_id"`
	Agent     string         `json:"agent"`
	Model     string         `json:"model,omitempty"`
	Result    core.RunResult `json:"result"`
	FinalText string         `json:"final_text,omitempty"`
	Compacted bool           `json:"compacted"`
	Messages  int            `json:"messages"`
	Events    int            `json:"events"`
	// RecordEpoch is the epoch of the Session's Record, for a client that
	// loses the Run's stream to resume the Session's stream with. Empty for a
	// Run that is not saved.
	RecordEpoch string `json:"record_epoch,omitempty"`
	// Reconnect is set when this Instance's drain stopped the Run before it
	// completed. By the time the Run returns, its Session is saved and
	// released, and so is every other Session of the drain.
	Reconnect *Reconnect `json:"reconnect,omitempty"`
}

// Run executes one Run synchronously. It returns a response and an error
// together, and the two answer different questions:
//
//   - err says whether the request succeeded as a whole: nil, a refusal before
//     the Run started (the response is the zero RunResponse and the error says
//     NotRun), or a failure of the Run itself or of saving it.
//   - A Run that started is settled in the response whatever err is: its
//     Result.Status, Result.Error, final text and usage describe it. A caller
//     that returns early on err != nil discards a settled Run, tools run and
//     all; read the response first when response.SessionID is not empty.
//   - err is non-nil for a Run that failed or was canceled, with the same error
//     as Result.Error, and for a Run whose Record could not be written
//     (ErrNotPersisted, with Result.Status failed). A Run that completed has
//     err nil, also when only the release of its Session failed.
//
// The zero response, with an empty SessionID, therefore means the request did
// not run; a non-empty SessionID means a Run started and settled.
func (r *Runner) Run(ctx context.Context, request RunRequest) (RunResponse, error) {
	return r.execute(ctx, request, nil, r.bounds.Queue)
}

// StreamRun executes one Run and delivers every Event of its stream to sink as
// it is produced, on the caller's goroutine: the Session's stored Events and
// its deltas, from the first Event of the Run to its RunEnded. The Run itself
// runs on another goroutine, and sink reads a Subscription, so a sink that is
// slow slows only itself: the Session never waits for it, and a stored Event
// the sink falls behind on is read again from the Record. A sink error is
// advisory: it stops delivery, not the Run. StreamRun returns after the Run
// settles and its last Event has been delivered.
func (r *Runner) StreamRun(ctx context.Context, request RunRequest, sink func(core.Event) error) (RunResponse, error) {
	return r.StreamRunAdmitted(ctx, request, nil, sink)
}

// StreamRunAdmitted is StreamRun with a call, on the caller's goroutine, once
// the Run has started: its run_started is stored, with its prompt, and none of
// its Events is delivered yet. So a caller that is told of the Run has a message
// that a crash cannot lose. A Run that is refused before that (draining, at
// capacity, past the activation limit, busy here or on another Instance, a
// Session that does not exist, an unknown Agent, a failed open), or whose first
// write fails, returns its error without the call and delivers nothing, so an
// endpoint can still answer the request with a status of its own before it
// starts to stream. A nil sink still gets the call, and its Events are not
// delivered.
func (r *Runner) StreamRunAdmitted(ctx context.Context, request RunRequest, admitted func(), sink func(core.Event) error) (RunResponse, error) {
	if sink == nil {
		if admitted == nil {
			return r.Run(ctx, request)
		}
		// The call still fires on admission: the Events go nowhere.
		sink = func(core.Event) error { return nil }
	}
	stream := &runStream{started: make(chan struct{})}
	done := make(chan streamOutcome, 1)
	go func() {
		result, err := r.execute(ctx, request, stream, r.bounds.Queue)
		done <- streamOutcome{result, err}
	}()
	var out streamOutcome
	ended := false
	select {
	case <-stream.started:
	case out = <-done:
		ended = true
	}
	switch {
	case stream.hasStarted():
		// [DATA-LOSS] the caller is told of the Run once its prompt is stored, so a message it was told of is in the Record.
		if stream.awaitStart(ctx) {
			call(admitted)
		}
	case out.err != nil && out.result.SessionID == "":
		// The Run was refused, and the caller answers with a status of its own.
		stream.close()
		return out.result, out.err
	}
	stream.deliver(ctx, sink)
	if !ended {
		out = <-done
	}
	return out.result, out.err
}

// streamOutcome is what the goroutine of a streamed Run returns.
type streamOutcome struct {
	result RunResponse
	err    error
}

// execute runs one Run for Run, StreamRun and Send, whose queue says what it does
// on a busy Session.
func (r *Runner) execute(ctx context.Context, request RunRequest, stream *runStream, queue QueuePolicy) (RunResponse, error) {
	out, err := r.admitAndServe(ctx, request, stream, queue)
	if out.SessionID == "" {
		// [CONTRACT] the zero response says that nothing ran, and so does its error, whichever layer refused the Run.
		return out, asNotRun(err)
	}
	out.RequestID = request.RequestID
	return out, err
}

func (r *Runner) admitAndServe(ctx context.Context, request RunRequest, stream *runStream, queue QueuePolicy) (RunResponse, error) {
	if err := request.validate(); err != nil {
		return RunResponse{}, err
	}
	task, err := r.resolveTask(ctx, request.Task, request.TaskSpec, request.Agent)
	if err != nil {
		return RunResponse{}, err
	}
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	handle := newRunHandle(request.SessionID, cancelRun)
	// The Run registers as it is admitted, in one step, so the limits count it
	// at once and Drain and AbortSession reach it even while it is still
	// loading its Session.
	release, err := r.admitRun(ctx, handle, admissionOf(request, task))
	if err != nil {
		return RunResponse{}, err
	}
	followed := false
	defer func() {
		if !followed {
			r.unregisterHandle(handle)
			release()
		}
	}()
	st := &runState{r: r, request: request, task: task, stream: stream, handle: handle, queue: queue, sessionID: request.SessionID}
	out, err := st.serve(ctx, runCtx)
	if st.leaves {
		// Messages the Run accepted after its last point of taking them run in
		// a Run that follows it, on this Instance and under the same
		// admission. This call returns with its own Run's result.
		followed = true
		r.followOn(ctx, handle, release)
		return out, err
	}
	return r.reconnectAfterDrain(ctx, handle, out, release), err
}

// validate refuses a request whose fields contradict each other or
// break a contract, before the Run is admitted.
func (request RunRequest) validate() error {
	if err := request.validatePrompt(); err != nil {
		return err
	}
	if request.SessionID != "" && (request.Task != "" || request.TaskSpec != nil) {
		return models.ErrorOf(models.CodeInvalidArgument, "a Run of a TaskSpec opens a new Session, so it takes no SessionID")
	}
	// [CONTRACT] a key under the Runner's prefix is refused, not dropped or overridden, before the Run is admitted or anything is written.
	if err := refuseReserved(request.Metadata, request.Update, request.PromptMetadata); err != nil {
		return err
	}
	// [CONTRACT] a client's negative timeout is refused, not read as no bound.
	if request.Timeout < 0 {
		return models.ErrorOf(models.CodeInvalidArgument, "timeout must not be negative")
	}
	return nil
}

// validatePrompt refuses a request that neither asks nor continues, and one that
// does both.
func (request RunRequest) validatePrompt() error {
	asks := strings.TrimSpace(request.Prompt) != ""
	switch {
	case !request.Continue && !asks:
		return models.ErrorOf(models.CodeInvalidArgument, "prompt is required")
	case request.Continue && (asks || len(request.PromptMetadata) > 0):
		return models.ErrorOf(models.CodeInvalidArgument, "continue takes no prompt")
	}
	return nil
}

// admitRun admits the Run and reports it: run_rejected with why when it is
// refused, run_requested when it is admitted.
func (r *Runner) admitRun(ctx context.Context, handle *runHandle, admission Admission) (func(), error) {
	header := sessionHeader(admission.SessionID)
	release, err := r.admit(ctx, handle, admission)
	if err != nil {
		why := RunRejectedWhyAtCapacity
		switch {
		case errors.Is(err, ErrDraining):
			why = RunRejectedWhyDraining
		case errors.Is(err, ErrOverloaded):
			why = RunRejectedWhyActivationLimit
		}
		r.announce(RunRejected{Header: header, Why: why}, admission.Agent)
		return nil, err
	}
	r.announce(RunRequested{Header: header, Agent: admission.Agent}, admission.Agent)
	return release, nil
}

// reconnectAfterDrain returns out, with Reconnect set when the drain stopped
// the Run before it completed.
func (r *Runner) reconnectAfterDrain(ctx context.Context, handle *runHandle, out RunResponse, release func()) RunResponse {
	if handle.stoppedByDrain() && out.Result.Status != core.RunStatusCompleted {
		// The drain stopped this Run, and it is saved and released. It
		// returns once every Run of the drain is, so the caller reconnects to
		// a Session that no Instance is still using.
		out.Reconnect = NewReconnect(reconnectWhyDraining)
		release()
		select {
		case <-r.runs.Drained():
		case <-ctx.Done():
		}
	}
	return out
}
