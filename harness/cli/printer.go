package cli

import (
	"crypto/rand"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// printer writes the Events of the Runs, from the watch's goroutine, and
// stops at the end of the last Run or of one that did not complete.
type printer struct {
	render renderer
	// after is the number of the last stored Event of the Session's past.
	after uint64
	mark  *progress
	// attached has one value once the watch is attached, started receives our
	// own submitted Run's ID once RunStarted arrives, and ended the end of the
	// Run of each prompt.
	attached chan struct{}
	started  chan models.RunID
	ended    chan core.RunEnded

	mu sync.Mutex
	// runs is the count of Runs still to end.
	runs int
	// request is the correlation ID of the prompt whose Run has not started,
	// submitted the Run started by our own prompt submission, and current the
	// Run being printed (which may also be a helper-report Run).
	request   string
	submitted models.RunID
	current   models.RunID
	done      bool
	failed    error
	helpers   helperRuns
}

func newPrinter(conv conversation) *printer {
	return &printer{
		render: conv.render, after: conv.after, runs: len(conv.prompts), mark: conv.mark,
		attached: make(chan struct{}, 1), started: make(chan models.RunID, 1), ended: make(chan core.RunEnded, len(conv.prompts)),
	}
}

// expect sets the correlation ID before submission, since a short reply
// may already be streaming by the time the Daemon acknowledges the POST.
func (p *printer) expect() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.submitted = ""
	select {
	case <-p.started:
	default:
	}
	p.request = rand.Text()
	return p.request
}

// awaitSubmitted returns our submission's RunID if already observed, or waits
// up to wait for a late RunStarted matching our RequestID before clearing the
// pending expectation so an interrupted admission still aborts its own Run.
// [CONCURRENCY] track submission ownership separately from printed helper Runs so admission cancel never aborts an unrelated Run.
func (p *printer) awaitSubmitted(wait time.Duration, stopped <-chan struct{}) models.RunID {
	p.mu.Lock()
	if p.submitted != "" {
		id := p.submitted
		p.mu.Unlock()
		return id
	}
	p.mu.Unlock()

	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case id := <-p.started:
		return id
	case <-stopped:
	case <-timer.C:
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.submitted != "" {
		return p.submitted
	}
	p.request = ""
	return ""
}

// belongs runs on the watch goroutine with mu held. Session-level events
// such as creation and claims have no Run ID and remain in the event log
// until the last prompt's Run ends.
func (p *printer) belongs(e core.Event) bool {
	if start, ok := e.(core.RunStarted); ok {
		switch {
		case p.request != "" && start.RequestID == p.request:
			p.current, p.submitted, p.request = start.RunID, start.RunID, ""
			select {
			case p.started <- start.RunID:
			default:
			}
		case p.helpers.started && contract.ByAgent(start.RequestID):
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
	number := e.Head().Number
	// [DATA-LOSS] the watch replays the Session from its start, and a Run of an earlier command must not count as one of this.
	if p.done || (number > 0 && number <= p.after) {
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
	if end.RunID == p.submitted {
		p.submitted = ""
	}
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
