package cli

import (
	"context"
	"errors"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// settleTick is how often the command asks whether the background helpers of
// its conversation have reported.
const settleTick = 200 * time.Millisecond

// helperRuns is what a printer knows of the background helpers its
// conversation started, and of the Runs their reports started. A Run started
// by a report names no request, unlike the Run of a prompt.
type helperRuns struct {
	// started says a Run printed here started a background helper.
	started bool
	// running says the Run being printed is one a report started.
	running bool
	// last is how the last Run a report started ended.
	last *core.RunEnded
	// seen is the number of the last stored Event the watch read.
	seen uint64
}

// see takes every Event the watch reads, printed or not.
func (h *helperRuns) see(e core.Event) {
	if e.Class() == core.EventClassStored {
		h.seen = max(h.seen, e.Head().Number)
	}
}

// note takes each Event printed, and marks a spawn call that went to the
// background.
func (h *helperRuns) note(e core.Event) {
	result, ok := e.(core.ToolResultCommitted)
	if ok && result.Message.ToolResult != nil && result.Message.ToolResult.Metadata[contract.MetaSpawnMode] == contract.SpawnModeNotify {
		h.started = true
	}
}

// settle waits until the background helpers the conversation started have
// reported and the Runs their reports started have ended, and fails when the
// last of those did not complete. A conversation with no such helper waits for
// nothing.
func (p *printer) settle(ctx context.Context, c *client.Client, session string) error {
	p.mu.Lock()
	started := p.helpers.started
	p.mu.Unlock()
	if !started {
		return nil
	}
	tick := time.NewTicker(settleTick)
	defer tick.Stop()
	for {
		settled, err := p.settled(ctx, c, session)
		switch {
		case ctx.Err() != nil:
			return p.leave(ctx, c, session)
		case err != nil:
			return err
		case settled:
			return p.reported()
		}
		select {
		case <-tick.C:
		case err := <-p.watched:
			return err
		case <-ctx.Done():
			return p.leave(ctx, c, session)
		}
	}
}

// settled says no report is on its way, no Run goes on, and the watch has
// read the Session to its end. A Run that did not complete settles at once.
func (p *printer) settled(ctx context.Context, c *client.Client, session string) (bool, error) {
	p.mu.Lock()
	done := p.done
	p.mu.Unlock()
	if done {
		return true, nil
	}
	info, err := c.Session(ctx, session)
	if err != nil || info.Running || info.Helpers > 0 {
		return false, err
	}
	head, err := lastEventOf(ctx, c, session)
	if err != nil {
		return false, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.helpers.seen >= head, nil
}

// reported is the outcome of the last Run a report started, or nil when no
// report started one.
func (p *printer) reported() error {
	p.mu.Lock()
	last := p.helpers.last
	p.mu.Unlock()
	if last == nil {
		return p.failure()
	}
	return p.outcome(*last)
}

// leave answers Control+C while the command waits for helpers: it stops the
// Run a report started, if one goes on. A helper itself goes on in the
// Daemon, as it does after Stop in the window.
func (p *printer) leave(ctx context.Context, c *client.Client, session string) error {
	p.mu.Lock()
	running := p.current != ""
	p.mu.Unlock()
	if !running {
		return errInterrupted
	}
	// [LIVENESS] a Daemon that does not answer cannot hold the command after Control+C.
	wait, cancel := context.WithTimeout(context.WithoutCancel(ctx), abortWait)
	defer cancel()
	return errors.Join(errInterrupted, c.Abort(wait, session))
}
