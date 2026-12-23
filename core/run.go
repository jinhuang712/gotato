package core

import (
	"context"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// sessionRun is the place of the Run in flight. It is the second of the
// Session's locks in order: events, then run, then queue (the queue's own lock
// is a leaf), and nothing is called into the host while mu is held.
type sessionRun struct {
	mu sync.Mutex
	// current is the Run in flight, or nil. mu guards it, and runShared of the
	// Run it points to.
	current *run
	// seeded are the keys the next Run starts held by (seedPause), and left those
	// the last Run left with its queues, for the host to take with them
	// (takePause). A left key holds no later Run of this Session by itself.
	seeded, left heldKeys
	// endingHook, for tests, runs when a Run has begun to write its end.
	endingHook func()
}

// run is one Run, from the prompt that starts it to its RunEnded. It is made
// when the Run begins and dropped when it is over, so a Run inherits nothing
// from the one before it. Its fields are used from the Session goroutine only,
// but for those of runShared.
type run struct {
	s       *Session
	id      models.RunID
	started time.Time
	caller  context.Context // the caller's, which the Run's last write uses
	ctx     context.Context // the Run's own, canceled by Abort
	// turn is the Turn the Run is at, zero before the first.
	turn models.TurnNumber
	// first is the number of Messages the Transcript held when the Run began.
	first int

	usage                  models.Usage
	toolCalls              uint32
	truncatedContinuations uint32
	textBytes              uint64
	reasoningBytes         uint64
	// batch is the Tool batch of the last committed assistant Message, while
	// some of its calls still have no committed result.
	batch openBatch

	runShared
}

// runShared is the part of a Run that Abort, Pause, Interrupt and the write of
// an Event reach from other goroutines. sessionRun.mu guards all of it.
type runShared struct {
	// ending says the Run is writing its end: no Abort starts a write, and no
	// Steer, FollowUp or Interrupt is taken into a queue (see fillControl).
	ending bool
	// open says the Run's span is open: its run_started is being written or is
	// written, and its run_ended is not. Only writeEvents changes it, under
	// events.mu and mu both. abortBeforeStart records an Abort that came
	// before; the write of run_started adds the abort_requested.
	open             bool
	abortBeforeStart bool
	// openTurn is the Turn open in the journal, or zero between Turns. Only
	// openSpan and closeSpan change it, under events.mu and mu both.
	openTurn models.TurnNumber
	// abortAsked says a stop of this Run was asked for: one stop of a Run is
	// one fact, so a later Abort has nothing left to stop and writes nothing.
	abortAsked bool
	// keeps says the ending Run leaves its queues for the host
	// (withQueueHandoff), so a message taken in meanwhile is kept, not dropped.
	keeps bool
	// stop cancels the Run, and callCancel the model call in flight, which an
	// Interrupt triggers.
	stop       context.CancelFunc
	callCancel context.CancelFunc
	// pause holds the Run at its safe points while it is paused (Pause).
	pause pauseGate
	// aborts counts the AbortRequested writes in flight, so the Run's RunEnded
	// is written after them: it is added to under mu while the Run is not
	// ending, and waited on once it is.
	aborts sync.WaitGroup
}

// begin makes a new Run under ctx the one in flight.
func (a *Session) begin(ctx context.Context) *run {
	r := &run{s: a, id: models.RunID(nextID("run")), started: time.Now(), caller: ctx}
	r.ctx, r.stop = context.WithCancel(ctx)
	a.run.mu.Lock()
	defer a.run.mu.Unlock()
	r.pause = newPauseGate(a.run.seeded)
	a.run.seeded, a.run.left = nil, nil
	a.run.current = r
	return r
}

// leave says the Run is over: none is in flight after it. A span whose
// run_ended was never written goes with it.
func (r *run) leave() {
	r.s.run.mu.Lock()
	r.s.run.current = nil
	r.s.run.mu.Unlock()
	r.stop()
}

// announce tells the host of the Run, which it can pause and resume by its ID
// from then on. A panic in the host's withRunStart function fails the Run.
func (r *run) announce() *models.RuntimeError {
	started := r.s.host.onRunStart
	if started == nil {
		return nil
	}
	// [LIVENESS] a panic in the host's withRunStart function fails this Run, not the process.
	if err := callHost("WithRunStart", func() error { started(r.id); return nil }); err != nil {
		return runtimeError(models.CodeExtensionFailure, "WithRunStart", PublicText(err, "withRunStart failed"), err)
	}
	return nil
}

// header is the Header of an Event of the Run at the Turn it is at.
func (r *run) header() Header { return NewHeader(r.s.def.id, r.id, r.turn) }

// deltaHeader is the Header of a delta of the Run: the Number is that of the
// last stored Event, which the delta follows.
func (r *run) deltaHeader() Header {
	header := r.header()
	header.Number = r.s.events.last.Load()
	return header
}

// flush writes the staged Events under the Run's ctx.
func (r *run) flush() *models.RuntimeError { return r.s.flush(r.ctx) }

// flushDone writes the staged Events of what is done already, such as a result
// committed in memory, so a canceled Run still stores them.
func (r *run) flushDone() *models.RuntimeError {
	ctx, cancel := finalContext(r.ctx)
	defer cancel()
	return r.s.flush(ctx)
}

func (r *run) metrics() RunMetrics {
	return RunMetrics{
		ElapsedMS:      millis(time.Since(r.started)),
		Turns:          uint32(r.turn),
		ToolCalls:      r.toolCalls,
		TextBytes:      r.textBytes,
		ReasoningBytes: r.reasoningBytes,
	}
}

// Abort cancels the current Run, and writes an AbortRequested Event before the
// Run's RunEnded. It does not close the Session, and it is a no-op when no Run
// is active.
func (a *Session) Abort() {
	a.run.mu.Lock()
	defer a.run.mu.Unlock()
	if r := a.run.current; r != nil {
		r.abort()
	}
}

// abort stops the Run. The caller holds sessionRun.mu.
func (r *run) abort() {
	// [CONTRACT] one stop of a Run is one fact: a Run that is stopping already gets no second abort_requested, and one that is writing its end gets none after its run_ended.
	if r.ending || r.abortAsked {
		return
	}
	r.abortAsked = true
	if r.open {
		// The Event is written beside the Run, whose last write waits for it.
		// It is counted while the Run cannot yet be ending.
		r.aborts.Add(1)
		go r.writeAbort()
	} else {
		// The Run's run_started is not written yet, and an abort_requested
		// before it would name a Run that has not begun: the write of
		// run_started adds the Event (see openSpan).
		r.abortBeforeStart = true
	}
	r.stop()
}

// writeAbort stores the AbortRequested of an Abort of a Run that has begun.
func (r *run) writeAbort() {
	defer r.aborts.Done()
	ctx, cancel := finalContext(context.Background())
	defer cancel()
	// [LIMITATION] the abort_requested is best effort: the Run stops either way, and no caller waits for the write.
	_ = r.s.write(ctx, AbortRequested{Header: r.s.nowHeader()})
}

// stopAsked reports whether an Abort of the Run was asked for.
func (r *run) stopAsked() bool {
	r.s.run.mu.Lock()
	defer r.s.run.mu.Unlock()
	return r.abortAsked
}
