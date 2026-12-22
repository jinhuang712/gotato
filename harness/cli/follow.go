package cli

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// abortWait bounds how long the command waits, after Control+C, for the Run
// it stopped to end.
const abortWait = 10 * time.Second

// conversation is what a run sends: its prompts in order, each on the same
// model and effort, with what writes their Runs and what to leave unprinted
// of the Session's past.
type conversation struct {
	prompts       []string
	attachments   []contract.Attachment
	model, effort string
	// render writes the Events of the Runs in the form the person asked for.
	render renderer
	// after is the number of the last stored Event the Session held before
	// the command: it and the Events before it are not printed.
	after uint64
	mark  *progress
}

// follow watches the Session, sends the first prompt once the watch is
// attached and each next one once the Run before it completed and the
// background helpers it started have reported (settle), and prints the Runs
// until the last ends or one does not complete. Control+C, a canceled ctx,
// stops the Run in flight and ends follow with errInterrupted.
func follow(ctx context.Context, c *client.Client, session string, conv conversation) error {
	// The watch outlives the interrupt: it must see the end of the Run that the interrupt stops.
	watchCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	p := &printer{
		render: conv.render, after: conv.after, runs: len(conv.prompts), mark: conv.mark,
		watched: make(chan error, 1), attached: make(chan struct{}, 1), ended: make(chan core.RunEnded, len(conv.prompts)),
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		p.watched <- c.Watch(watchCtx, session, client.Watcher{Apply: p.apply, Reset: func() {}, State: p.state})
	}()
	// [CONCURRENCY] the watch ends before follow returns, so nothing is written to out after it.
	defer func() {
		cancel()
		<-stopped
		p.mark.clear()
	}()
	select {
	case <-p.attached:
	case err := <-p.watched:
		return err
	case <-ctx.Done():
		return errInterrupted
	}
	for _, text := range conv.prompts {
		// [CONTRACT] A stopped batch must never submit the next prompt.
		if ctx.Err() != nil {
			return errInterrupted
		}
		request := contract.Prompt{RequestID: p.expect(), Text: text, Model: conv.model, Effort: conv.effort, Attachments: conv.attachments}
		conv.attachments = nil
		if err := prompt(ctx, c, session, request, p); err != nil {
			return err
		}
		if err := p.settle(ctx, c, session); err != nil {
			return err
		}
	}
	return nil
}

// prompt sends one prompt and waits for its Run to end, and fails unless it
// completed. An interrupt while it waits stops the Run.
func prompt(ctx context.Context, c *client.Client, session string, pr contract.Prompt, p *printer) error {
	// The request is short and local, and an interrupt during it is taken at once below.
	if err := c.Prompt(context.WithoutCancel(ctx), session, pr); err != nil {
		return err
	}
	var ticks <-chan time.Time
	if p.mark != nil {
		timer := time.NewTicker(markTick)
		defer timer.Stop()
		ticks = timer.C
	}
	for {
		select {
		case <-ticks:
			p.drawMark()
		case err := <-p.watched:
			return err
		case end := <-p.ended:
			return p.outcome(end)
		case <-ctx.Done():
			return interrupt(ctx, c, session, p)
		}
	}
}

// outcome is nil for a Run that completed, and else the error that says how
// it ended, or what could not be written of it.
func (p *printer) outcome(end core.RunEnded) error {
	if err := p.failure(); err != nil {
		return err
	}
	switch {
	case end.Status == core.RunStatusCompleted:
		return nil
	case end.Error == "":
		return fmt.Errorf("the Run ended as %s: %s", end.Status, end.Cause)
	default:
		return fmt.Errorf("the Run ended as %s: %s: %s", end.Status, end.Cause, end.Error)
	}
}

// interrupt stops the Run of the Session, as Stop does in the window, and
// waits for its end. It always returns errInterrupted, with what went wrong
// in stopping the Run.
func interrupt(ctx context.Context, c *client.Client, session string, p *printer) error {
	// [LIVENESS] a Daemon that does not answer cannot hold the command after Control+C.
	wait, cancel := context.WithTimeout(context.WithoutCancel(ctx), abortWait)
	defer cancel()
	if err := c.Abort(wait, session); err != nil {
		return errors.Join(errInterrupted, err)
	}
	select {
	case err := <-p.watched:
		return errors.Join(errInterrupted, err)
	case <-p.ended:
		return errInterrupted
	case <-wait.Done():
		return errors.Join(errInterrupted, wait.Err())
	}
}

// printer writes the Events of the Runs, from the watch's goroutine, and
// stops at the end of the last Run or of one that did not complete.
type printer struct {
	render renderer
	// after is the number of the last stored Event of the Session's past.
	after uint64
	// runs is the count of Runs still to end.
	runs     int
	attached chan struct{}
	ended    chan core.RunEnded
	mark     *progress

	watched chan error
	mu      sync.Mutex
	request string
	current models.RunID
	done    bool
	failed  error
	helpers helperRuns
}

// expect sets the correlation ID before submission, since a short reply
// may already be streaming by the time the Daemon acknowledges the POST.
func (p *printer) expect() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.request = rand.Text()
	return p.request
}

// belongs runs on the watch goroutine with mu held. Session-level events
// such as creation and claims have no Run ID and remain in the event log
// until the last prompt's Run ends.
func (p *printer) belongs(e core.Event) bool {
	if start, ok := e.(core.RunStarted); ok {
		switch {
		case p.request != "" && start.RequestID == p.request:
			p.current, p.request = start.RunID, ""
		case p.helpers.started && start.RequestID == "":
			p.current, p.helpers.running = start.RunID, true
		}
	}
	id := e.Head().RunID
	if id == "" {
		return p.runs > 0 || p.current != ""
	}
	return id == p.current
}

// apply prints one Event, and nothing of the Session's past or after the last
// Run's end.
func (p *printer) apply(e core.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.helpers.see(e)
	// [DATA-LOSS] the watch replays the Session from its start, and a Run of an earlier command must not count as one of this.
	if p.done || (e.Class() == core.EventClassStored && e.Head().Number <= p.after) {
		return
	}
	// [CONCURRENCY] A peer can finish its Run between attachment and submission.
	if !p.belongs(e) {
		return
	}
	end, ended := e.(core.RunEnded)
	// [CONTRACT] The mark is erased before the answer reaches the terminal.
	if ended {
		p.mark.clear()
	}
	p.failed = errors.Join(p.failed, p.render.render(e))
	p.helpers.note(e)
	if ended {
		p.end(end)
	}
}

// end takes the end of the Run being printed. The caller holds mu.
func (p *printer) end(end core.RunEnded) {
	p.current = ""
	p.done = end.Status != core.RunStatusCompleted
	if p.helpers.running {
		p.helpers.running, p.helpers.last = false, &end
		return
	}
	p.runs--
	p.done = p.done || (p.runs == 0 && !p.helpers.started)
	p.ended <- end
}

// state reports the first time the watch is attached.
func (p *printer) state(state client.ConnState, _ error) {
	if state != client.ConnStateConnected {
		return
	}
	select {
	case p.attached <- struct{}{}:
	default:
	}
}

// failure is what printing could not write.
func (p *printer) failure() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.failed
}
