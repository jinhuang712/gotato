package cli

import (
	"context"
	"errors"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// settleTick is how often the command asks whether the background helpers of
// its conversation have reported.
const settleTick = 200 * time.Millisecond

// helperRuns is what a printer knows of the background helpers its
// conversation started, and of the Runs their reports started. A Run started by a
// report names no request, unlike the Run of what a person sends, which each
// Client names.
// [LIMITATION] a Run that follows with the messages the Run before it left names none either, so what another Client queued at the last moment is printed as the answer to a report.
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
	h.seen, _ = contract.Advance(h.seen, e.Class(), e.Head().Number)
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
func (f *follower) settle(ctx context.Context) error {
	if !f.printer.startedHelper() {
		return nil
	}
	tick := time.NewTicker(settleTick)
	defer tick.Stop()
	for {
		settled, err := f.settled(ctx)
		switch {
		case ctx.Err() != nil:
			return f.leave(ctx)
		case err != nil:
			return err
		case settled:
			return f.printer.reported()
		}
		select {
		case <-tick.C:
		case err := <-f.watched:
			return err
		case <-ctx.Done():
			return f.leave(ctx)
		}
	}
}

// startedHelper reports whether a Run printed here started a background
// helper.
func (p *printer) startedHelper() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.helpers.started
}

// printing reports whether a Run printed here goes on.
func (p *printer) printing() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.current != ""
}

// settled says no report is on its way, no Run goes on, and the watch has
// read the Session to its end. A Run that did not complete settles at once.
func (f *follower) settled(ctx context.Context) (bool, error) {
	p := f.printer
	p.mu.Lock()
	done := p.done
	p.mu.Unlock()
	if done {
		return true, nil
	}
	info, err := f.client.Session(ctx, f.session)
	if err != nil || info.Running || info.Helpers > 0 {
		return false, err
	}
	head, err := lastEventOf(ctx, f.client, f.session)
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
func (f *follower) leave(ctx context.Context) error {
	if !f.printer.printing() {
		return errInterrupted
	}
	wait, cancel := afterInterrupt(ctx)
	defer cancel()
	return errors.Join(errInterrupted, f.client.Abort(wait, f.session))
}
