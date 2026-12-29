package host

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/runtime/host/internal/clock"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// repairsPerTTL is how many times the repairs are tried in one Liveness TTL, so
// a Session is busy under an idle holder for a third of it after the store
// returns, and not for good.
const repairsPerTTL = 3

// repairs holds the Sessions whose release write failed, and writes their
// release again. The Claim still names this Instance, so each is busy under a
// live holder until the write lands.
//
// They have a ticker of their own. A write of a release outlives the ctx of its
// caller, so on the goroutine of the heartbeat one stalled write would hold
// back the renewals, and with them every Session of the Instance.
type repairs struct {
	clock clock.Clock
	every time.Duration
	// repair releases one Session, and reports whether it needs no more attempts.
	repair func(ctx context.Context, sessionID string) bool

	mu  sync.Mutex
	ids map[string]struct{}
	// ticker is nil until the first mark. halt ends the pass that is going.
	ticker  *clock.Ticker
	halt    context.CancelFunc
	stopped bool
}

// mark remembers a Session whose release write failed, for the next pass.
func (p *repairs) mark(sessionID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return
	}
	if p.ticker == nil {
		var ctx context.Context
		ctx, p.halt = context.WithCancel(context.Background())
		p.ids = map[string]struct{}{}
		p.ticker = clock.Every(p.clock, p.every, func() { p.pass(ctx) })
	}
	p.ids[sessionID] = struct{}{}
}

// take returns the marked Sessions and clears their marks, so a mark set from
// now on is a new failure.
func (p *repairs) take() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	ids := slices.Collect(maps.Keys(p.ids))
	clear(p.ids)
	return ids
}

// pass writes again the release of each marked Session. One that is no longer
// this Instance's, or no longer busy, or gone, is forgotten.
func (p *repairs) pass(ctx context.Context) {
	// [LIVENESS] a store that hangs on a load ends the pass, and the next one tries again.
	ctx, cancel := context.WithTimeout(ctx, p.every)
	defer cancel()
	for _, id := range p.take() {
		if !p.repair(ctx, id) {
			p.mark(id)
		}
	}
}

// stop ends the repairs, and returns once a pass that is going has.
func (p *repairs) stop() {
	p.mu.Lock()
	ticker, halt := p.ticker, p.halt
	p.stopped = true
	p.mu.Unlock()
	if ticker != nil {
		halt()
		ticker.Stop()
	}
}

// repairRelease releases one Session, under the Session's lock when it is free.
// It reports whether the Session needs no more attempts.
func (r *Runner) repairRelease(ctx context.Context, sessionID string) bool {
	// [OWNERSHIP] a Run holding the Session lock owns its release, and may have made the mark; it stays for the next pass.
	if r.locks.tryAcquire(sessionID) != nil {
		return false
	}
	defer r.locks.release(sessionID)
	writer, err := r.loadToClaim(ctx, sessionID)
	if err != nil {
		// A Session that is gone has nothing to release.
		return errors.Is(err, record.ErrNotFound)
	}
	// [OWNERSHIP] only a Claim held by this Instance is released here.
	if claim, busy := writer.Record().Holder(); !busy || claim.Instance != r.id() {
		return true
	}
	err = r.settleRecord(ctx, writer)
	return err == nil || errors.Is(err, record.ErrNotFound)
}

// settleRecord claims a loaded Session and releases it in one write, which
// settles what its last writer left: its Run is ended as interrupted.
func (r *Runner) settleRecord(ctx context.Context, writer *store.Writer) error {
	rec := writer.Record()
	feed := r.feeds.use(keyOf(rec), agentName(rec))
	defer feed.done()
	r.keepLive(rec)
	if err := claimIdleWriter(writer, ctx, claimWhyOf(rec), feed.publish); err != nil {
		return err
	}
	r.endOutdated(ctx, rec.ID(), rec.RecordEpoch())
	return nil
}
