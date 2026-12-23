package core

import (
	"context"
	"sync"

	"github.com/jinhuang712/gotato/models"
)

// Close stops the Session: it takes no new Run, lets the one in flight finish
// (Abort ends it sooner), and drops the messages still queued. A paused Run
// ends as canceled where it waits, or would next. Close returns when
// the Session's goroutine is done, or ctx.Err() if ctx ends first, and it is
// safe to call more than once.
func (a *Session) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	a.life.closeOnce.Do(func() { close(a.life.closeSignal) })
	select {
	case <-a.life.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// loop is the Session goroutine: it takes one command at a time, and runs it
// to its end, until Close.
func (a *Session) loop() {
	defer a.finishClose()
	for {
		select {
		case <-a.life.closeSignal:
			return
		case cmd := <-a.life.commands:
			result, err := a.serve(cmd)
			// [CONCURRENCY] the caller that receives the result must be able to start its next operation at once, not find this command's token held and be told Busy.
			a.life.giveBack()
			cmd.result <- promptResponse{result: result, err: err}
		}
	}
}

// serve runs one Prompt or Continue command.
func (a *Session) serve(cmd sessionCommand) (RunResult, error) {
	if err := a.life.admissionError(cmd.operation); err != nil {
		return RunResult{}, err
	}
	if cmd.prompt == nil {
		messages, failure := a.history.messages()
		if failure != nil {
			return RunResult{}, failure
		}
		if err := validateContinuable(messages); err != nil {
			return RunResult{}, err
		}
	}
	return a.executeRun(cmd.ctx, cmd.prompt)
}

func (a *Session) finishClose() {
	a.dropLeftoverControl()
	// The keys a Run left go with the messages it left.
	a.takePause()
	if a.events.ownFeed {
		// A Session that owns its Feed says it left, and ends its streams.
		// A host's Feed outlives the Session, and the host closes it.
		a.events.feed.publish(SessionUnloaded{Header: NewHeader(a.def.id, "", 0), Why: UnloadWhyClose})
		a.events.feed.Close()
	}
	close(a.life.done)
}

// dropLeftoverControl reports a message that waited in a queue when the Session
// closed, which no Run will take: one that arrived after its Run had written
// its last boundary. Each is a MessageDropped, so a caller that was told it
// was queued also learns that it was not taken.
func (a *Session) dropLeftoverControl() {
	for _, c := range a.queue.seal() {
		a.drop(c, DropWhySessionClosed)
	}
}

// sessionLife is the Session's life: the commands its goroutine takes, the
// token that admits one Run at a time, and its close. It holds no lock and no
// status of its own: the channels are the facts that status reads.
type sessionLife struct {
	commands  chan sessionCommand
	admission chan struct{}
	// closeSignal is closed by the first Close, done when the goroutine ended.
	closeSignal chan struct{}
	closeOnce   sync.Once
	done        chan struct{}
}

func newSessionLife() *sessionLife {
	return &sessionLife{
		commands:    make(chan sessionCommand),
		admission:   make(chan struct{}, 1),
		closeSignal: make(chan struct{}),
		done:        make(chan struct{}),
	}
}

// status is where the Session is in its life. Idle says that a Prompt would
// not be refused as busy.
func (l *sessionLife) status() SessionStatus {
	switch {
	case isClosed(l.done):
		return SessionStatusClosed
	case isClosed(l.closeSignal):
		return SessionStatusClosing
	case len(l.admission) > 0:
		return SessionStatusBusy
	}
	return SessionStatusIdle
}

// take takes the admission token for operation, or says why it cannot be had.
func (l *sessionLife) take(operation string) error {
	if err := l.admissionError(operation); err != nil {
		return err
	}
	select {
	case l.admission <- struct{}{}:
		return nil
	default:
		return runtimeError(models.CodeBusy, operation, "Session is already processing a Run", nil)
	}
}

// giveBack returns the admission token.
func (l *sessionLife) giveBack() { <-l.admission }

// admissionError is the error for an operation on a Session that is closing
// or closed, and nil otherwise.
func (l *sessionLife) admissionError(operation string) error {
	switch l.status() {
	case SessionStatusClosing:
		return runtimeError(models.CodeSessionClosing, operation, "Session is closing", nil)
	case SessionStatusClosed:
		return runtimeError(models.CodeSessionClosed, operation, "Session is closed", nil)
	default:
		return nil
	}
}

// isClosed reports whether signal, on which nothing is ever sent, is closed.
func isClosed(signal <-chan struct{}) bool {
	select {
	case <-signal:
		return true
	default:
		return false
	}
}
