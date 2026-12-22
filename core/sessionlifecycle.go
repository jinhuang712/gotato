package core

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/jinhuang712/gotato/models"
)

// Abort cancels the current Run, and writes an AbortRequested Event before the
// Run's RunEnded. It does not close the Session, and it is a no-op when no Run
// is active.
func (a *Session) Abort() { a.abort() }

// abortAsked reports whether a stop of the current Run was asked for.
func (a *Session) abortAsked() bool {
	a.run.mu.Lock()
	defer a.run.mu.Unlock()
	return a.run.abortAsked
}

// abort cancels the Run in flight, if any, and reports whether there was one.
func (a *Session) abort() bool {
	a.run.mu.Lock()
	stop := a.run.stop
	if stop == nil || a.run.ending {
		// No Run, or one that is writing its end: an abort_requested after
		// run_ended would say the Abort came after the Run.
		a.run.mu.Unlock()
		return false
	}
	if a.run.abortAsked {
		// [CONTRACT] one stop of a Run is one fact: the Run is stopping already, and a Record holds one abort_requested for it.
		a.run.mu.Unlock()
		return true
	}
	a.run.abortAsked = true
	if !a.run.open {
		// The Run's run_started is not written yet, and an abort_requested
		// before it would name a Run that has not begun: the Run only stops,
		// and the write of run_started adds the Event (see openSpan).
		a.run.abortBeforeStart = true
		a.run.mu.Unlock()
		stop()
		return true
	}
	// The Run stops at once; the Event is written beside it, and the Run's
	// last write waits for it. It is counted while the Run cannot yet be
	// ending.
	a.run.aborts.Add(1)
	a.run.mu.Unlock()
	go func() {
		defer a.run.aborts.Done()
		ctx, cancel := finalContext(context.Background())
		defer cancel()
		// [LIMITATION] the abort_requested is best effort: the Run stops either way, and no caller waits for the write.
		_ = a.writeNow(ctx, AbortRequested{Header: a.nowHeader()})
	}()
	stop()
	return true
}

// admissionError is the error for an operation on a Session that is closing
// or closed, and nil otherwise.
func (a *Session) admissionError(operation string) error {
	switch a.Status() {
	case SessionStatusClosing:
		return runtimeError(models.CodeSessionClosing, operation, "Session is closing", nil)
	case SessionStatusClosed:
		return runtimeError(models.CodeSessionClosed, operation, "Session is closed", nil)
	default:
		return nil
	}
}

// Close stops the Session: it takes no new Run, lets the one in flight finish
// (Abort ends it sooner), and drops the messages still queued. A paused Run
// ends as canceled where it waits, or would next. Close returns when
// the Session's goroutine is done, or ctx.Err() if ctx ends first, and it is
// safe to call more than once.
func (a *Session) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	a.life.closeOnce.Do(func() {
		a.life.closeRequested.Store(true)
		a.life.setStatus(SessionStatusClosing)
		close(a.life.closeSignal)
	})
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
	a.life.setStatus(SessionStatusIdle)
	close(a.life.ready)
	defer a.finishClose()

	for {
		select {
		case <-a.life.closeSignal:
			return
		case cmd := <-a.life.commands:
			if closing := a.serve(cmd); closing {
				return
			}
		}
	}
}

// serve runs one Prompt or Continue command and delivers its result. It
// reports whether the Session is closing, so its goroutine ends.
func (a *Session) serve(cmd sessionCommand) (closing bool) {
	operation := "Prompt"
	if cmd.kind == commandContinue {
		operation = "Continue"
	}
	err := a.admissionError(operation)
	if err == nil && cmd.kind == commandContinue {
		if messages, failure := a.history.messages(); failure != nil {
			err = failure
		} else {
			err = validateContinuable(messages)
		}
	}
	if err != nil {
		a.reply(cmd, promptResponse{err: err})
		return false
	}
	a.life.setStatus(SessionStatusBusy)
	var prompt *models.Message
	if cmd.kind == commandPrompt {
		prompt = &cmd.message
	}
	result, err := a.executeRun(cmd.ctx, prompt, cmd.source)
	closing = a.life.closeRequested.Load()
	resp := promptResponse{result: result, err: err}
	if closing {
		a.reply(cmd, resp)
	} else {
		a.replyIdle(cmd, resp)
	}
	return closing
}

// reply gives the admission token back, and only then delivers resp to the
// caller.
// [CONCURRENCY] the caller that receives resp must be able to start its next operation at once, not find this command's token held and be told Busy.
func (a *Session) reply(cmd sessionCommand, resp promptResponse) {
	<-a.life.admission
	cmd.result <- resp
}

// replyIdle is reply for a Session that stays open: it records Idle once the
// admission token is back, before it delivers resp.
func (a *Session) replyIdle(cmd sessionCommand, resp promptResponse) {
	<-a.life.admission
	a.life.setStatus(SessionStatusIdle)
	cmd.result <- resp
}

func (a *Session) finishClose() {
	a.dropLeftoverControl()
	// The keys a Run left go with the messages it left.
	a.takePause()
	a.life.setStatus(SessionStatusClosed)
	if a.events.ownFeed {
		// A Session that owns its Feed says it left, and ends its streams.
		// A host's Feed outlives the Session, and the host closes it.
		a.events.feed.publish(SessionUnloaded{Header: NewHeader(a.def.id, "", 0), Why: "close"})
		a.events.feed.Close()
	}
	a.life.doneOnce.Do(func() { close(a.life.done) })
}

// dropLeftoverControl reports a message that waited in a queue when the Session
// closed, which no Run will take: one that arrived after its Run had written
// its last boundary. Each is a MessageDropped, so a caller that was told it
// was queued also learns that it was not taken.
func (a *Session) dropLeftoverControl() {
	for _, queued := range a.queue.seal() {
		// [LIMITATION] the message_dropped is best effort: the Session is closing, and one the Journal refuses leaves its message_queued open in the Record.
		_ = a.writeNow(context.Background(), MessageDropped{Header: a.nowHeader(), MessageID: queued.message.ID, Source: queued.source, Why: "session_closed"})
	}
}

// sessionLife is the Session's life: the commands its goroutine takes, the
// token that admits one Run at a time, its status and its close. It holds no
// lock: its state is channels and atomics, so a caller never waits on it.
type sessionLife struct {
	commands  chan sessionCommand
	admission chan struct{}
	// status is the encoded SessionStatus.
	status atomic.Uint32
	// closeRequested says Close was called; closeSignal is closed by the first.
	closeRequested atomic.Bool
	closeSignal    chan struct{}
	closeOnce      sync.Once
	// ready is closed when the goroutine is serving, done when it has ended.
	ready    chan struct{}
	done     chan struct{}
	doneOnce sync.Once
}

// init makes the channels; it is called once, before the goroutine starts.
func (l *sessionLife) init() {
	l.commands = make(chan sessionCommand)
	l.admission = make(chan struct{}, 1)
	l.closeSignal = make(chan struct{})
	l.ready = make(chan struct{})
	l.done = make(chan struct{})
}

// setStatus stores a status.
func (l *sessionLife) setStatus(status SessionStatus) {
	l.status.Store(encodeSessionStatus(status))
}

// The numbers a SessionStatus is stored as, atomically.
const (
	statusCodeUnknown uint32 = iota
	statusCodeCreated
	statusCodeIdle
	statusCodeBusy
	statusCodeClosing
	statusCodeClosed
)

// encodeSessionStatus maps a status to the number stored atomically.
func encodeSessionStatus(status SessionStatus) uint32 {
	switch status {
	case SessionStatusCreated:
		return statusCodeCreated
	case SessionStatusIdle:
		return statusCodeIdle
	case SessionStatusBusy:
		return statusCodeBusy
	case SessionStatusClosing:
		return statusCodeClosing
	case SessionStatusClosed:
		return statusCodeClosed
	default:
		return statusCodeUnknown
	}
}

// decodeSessionStatus is the inverse of encodeSessionStatus.
func decodeSessionStatus(status uint32) SessionStatus {
	switch status {
	case statusCodeCreated:
		return SessionStatusCreated
	case statusCodeIdle:
		return SessionStatusIdle
	case statusCodeBusy:
		return SessionStatusBusy
	case statusCodeClosing:
		return SessionStatusClosing
	case statusCodeClosed:
		return SessionStatusClosed
	default:
		return SessionStatusCreated
	}
}
