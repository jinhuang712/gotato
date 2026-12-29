package cli

import (
	"context"
	"errors"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// abortWait bounds how long the command waits, after Control+C, for the Run
// it stopped to end.
const abortWait = 10 * time.Second

// admitTimeout bounds waiting for the Daemon to admit one Prompt request.
// [LIVENESS] a stalled Daemon must not strand the CLI past timeout or Control+C during admission.
const (
	admitTimeout   = 30 * time.Second
	unackStartWait = 750 * time.Millisecond
)

// conversation is what a run sends: its prompts in order, each on the same
// model and effort, with what writes their Runs and what to leave unprinted
// of the Session's past.
type conversation struct {
	prompts []string
	// attachments go with the first prompt.
	attachments   []contract.Attachment
	model, effort string
	// render writes the Events of the Runs in the form the person asked for.
	render renderer
	// after is the number of the last stored Event the Session held before
	// the command: it and the Events before it are not printed.
	after uint64
	mark  *progress
}

// follower sends the prompts of a conversation to a Session and prints what
// comes of them.
type follower struct {
	client  *client.Client
	session string
	printer *printer
	// watched is how the watch ended by itself, and stopped closes when its
	// goroutine returns.
	watched chan error
	stopped chan struct{}
}

// follow watches the Session, sends the first prompt once the watch is
// attached and each next one once the Run before it completed and the
// background helpers it started have reported (settle), and prints the Runs
// until the last ends or one does not complete. Control+C, a canceled ctx,
// stops the Run in flight and ends follow with errInterrupted.
func follow(ctx context.Context, c *client.Client, session string, conv conversation) error {
	// The watch outlives the interrupt: it must see the end of the Run that the interrupt stops.
	watchCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	p := newPrinter(conv)
	stopped := make(chan struct{})
	f := &follower{client: c, session: session, printer: p, watched: make(chan error, 1), stopped: stopped}
	go func() {
		defer close(stopped)
		// A replaced Record needs no Reset here: the Runs are known by their IDs, and what is numbered as the past was stays unprinted.
		f.watched <- c.Watch(watchCtx, session, client.Watcher{Apply: p.apply, State: p.state})
	}()
	// [CONCURRENCY] the watch ends before follow returns, so nothing is written to out after it.
	defer func() {
		cancel()
		<-stopped
		p.mark.clear()
	}()
	select {
	case <-p.attached:
	case err := <-f.watched:
		return err
	case <-ctx.Done():
		return errInterrupted
	}
	return f.sendAll(ctx, conv)
}

// sendAll sends each prompt once all that came of the one before it has ended.
func (f *follower) sendAll(ctx context.Context, conv conversation) error {
	for i, text := range conv.prompts {
		// [CONTRACT] A stopped batch must never submit the next prompt.
		if ctx.Err() != nil {
			return errInterrupted
		}
		request := contract.Prompt{RequestID: f.printer.expect(), Text: text, Model: conv.model, Effort: conv.effort}
		if i == 0 {
			request.Attachments = conv.attachments
		}
		if err := f.send(ctx, request); err != nil {
			return err
		}
		if err := f.settle(ctx); err != nil {
			return err
		}
	}
	return nil
}

// send sends one prompt and waits for its Run to end, and fails unless it
// completed. An interrupt while it waits stops the Run.
func (f *follower) send(ctx context.Context, prompt contract.Prompt) error {
	if err := f.admit(ctx, prompt); err != nil {
		return err
	}
	var ticks <-chan time.Time
	if f.printer.mark != nil {
		timer := time.NewTicker(markTick)
		defer timer.Stop()
		ticks = timer.C
	}
	for {
		select {
		case <-ticks:
			f.printer.drawMark()
		case err := <-f.watched:
			return err
		case end := <-f.printer.ended:
			return f.printer.outcome(end)
		case <-ctx.Done():
			return f.interrupt(ctx)
		}
	}
}

// admit submits prompt bounded by admitTimeout, aborting on failure only if
// the watch already observed our RequestID as the active Run.
func (f *follower) admit(ctx context.Context, prompt contract.Prompt) error {
	admitCtx, cancel := context.WithTimeout(ctx, admitTimeout)
	err := f.client.Prompt(admitCtx, f.session, prompt)
	cancel()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return f.abortUnacknowledged(ctx)
	}
	if errors.Is(admitCtx.Err(), context.DeadlineExceeded) {
		if runID := f.printer.awaitSubmitted(unackStartWait, f.stopped); runID != "" {
			f.bestEffortAbortRun(ctx, runID)
		}
		// Return a distinct error (not context.DeadlineExceeded) so a stalled
		// admission is not mistaken for the user's --timeout.
		return errors.New("the Daemon did not admit the prompt in time")
	}
	return err
}

// abortUnacknowledged waits briefly for a late RunStarted matching our
// RequestID and stops only that Run atomically via AbortRun, so interrupting
// during admission neither leaks our Run nor terminates another client's Run.
func (f *follower) abortUnacknowledged(ctx context.Context) error {
	if runID := f.printer.awaitSubmitted(unackStartWait, f.stopped); runID != "" {
		f.bestEffortAbortRun(ctx, runID)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ctx.Err()
	}
	return errInterrupted
}

func (f *follower) bestEffortAbortRun(ctx context.Context, runID models.RunID) {
	wait, cancel := afterInterrupt(ctx)
	defer cancel()
	_ = f.client.AbortRun(wait, f.session, runID)
}

// interrupt stops the Run of the Session, as Stop does in the window, and
// waits for its end. It always returns errInterrupted, with what went wrong
// in stopping the Run.
func (f *follower) interrupt(ctx context.Context) error {
	wait, cancel := afterInterrupt(ctx)
	defer cancel()
	if err := f.client.Abort(wait, f.session); err != nil {
		return errors.Join(errInterrupted, err)
	}
	select {
	case err := <-f.watched:
		return errors.Join(errInterrupted, err)
	case <-f.printer.ended:
		return errInterrupted
	case <-wait.Done():
		return errors.Join(errInterrupted, wait.Err())
	}
}

// afterInterrupt is a context for what is still to be done once Control+C
// ended ctx.
//
// [LIVENESS] a Daemon that does not answer cannot hold the command after Control+C.
func afterInterrupt(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), abortWait)
}
