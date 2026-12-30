package host

import (
	"context"
	"errors"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host/internal/warm"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// claimed is a Session this Instance holds: from the write that claimed it to
// the one that releases it, or the delete of its Record. It ends in one of two
// ways. The Session is idle in memory again, as a warm copy, or it is gone from
// memory, which the Instance's subscribers are told once, with why, when a copy
// was there before.
//
// The caller holds the Session's lock for as long, so it has no lock of its
// own.
type claimed struct {
	r      *Runner
	writer *store.Writer
	// feed is the Record's Feed, held for as long as the Writer may write.
	feed *feedUse
	// from is the warm copy the Session was claimed on, and nil when it was
	// loaded or created.
	from *warm.Entry[*warmCopy]
	// before counts what the Writer wrote before the claim, for earlier Runs.
	before store.WriteStats
	// agent is the AgentProfile the Session ran with, for its warm copy.
	agent *profile.AgentProfile

	over bool
	err  error
}

// withClaim runs work on a Session that this Instance claims for it, under the
// Session's lock, and releases the Session. A Session that is busy here is
// waited for or refused as queue says. Of two errors work's is the one returned.
func (r *Runner) withClaim(ctx context.Context, sessionID string, queue QueuePolicy, work func(*claimed) error) error {
	return r.sessionLock(ctx, sessionID, queue, func() error {
		c, err := r.claim(ctx, sessionID, unwatched)
		if err != nil {
			return err
		}
		err = work(c)
		if releaseErr := c.release(ctx); err == nil {
			err = releaseErr
		}
		return err
	})
}

// watcher is given the Record's Feed before the claim is written, so whoever
// follows the Session from its claim on misses nothing. It is given another one
// when the claim is lost and the Session is loaded again.
type watcher func(feed *core.Feed) error

// unwatched is the watcher of a claim that nobody follows.
func unwatched(*core.Feed) error { return nil }

// take claims the Record of writer, which holds no Claim, for the reason why.
func (r *Runner) take(ctx context.Context, writer *store.Writer, why core.ClaimWhy, watch watcher) (*claimed, error) {
	rec := writer.Record()
	c := &claimed{r: r, writer: writer, feed: r.feeds.use(keyOf(rec), agentName(rec)), before: writer.Stats()}
	err := watch(c.feed.Feed)
	if err == nil {
		r.keepLive(rec)
		err = r.landed(rec, claimWriter(writer, ctx, why, c.feed.publish))
	}
	if err != nil {
		c.feed.done()
		return nil, err
	}
	r.endOutdated(ctx, rec.ID(), rec.RecordEpoch())
	return c, nil
}

// keepLive readies rec, which this Instance is about to claim, so that the claim
// does not drop the messages that wait here for a Run to follow, and drops every
// other one that waits in rec, also when rec is a warm copy. What proves it is
// the inbox that holds each, and not the name of the last writer.
// [DATA-LOSS] a message dropped as left by a writer that is gone, and then run, has two ends in the Record.
func (r *Runner) keepLive(rec *record.Record) {
	var live []models.MessageID
	for _, handle := range r.runs.Of(rec.ID()) {
		live = append(live, handle.inbox.Waiting()...)
	}
	stillWaiting(rec, live)
}

// landed returns err, the result of the first write of rec for this Instance. A
// store failure leaves unknown whether the write landed, so it is reported and
// the Session is left to the repair.
// [LIVENESS] a Claim that landed with no Writer would hold the Session busy under this Instance for good.
func (r *Runner) landed(rec *record.Record, err error) error {
	if models.IsCode(err, models.CodeStoreFailure) {
		r.repairs.mark(rec.ID())
		r.noteFailure(err, rec)
	}
	return err
}

// release writes everything queued and gives the Claim back, once: a later call
// returns what the first did. It reports a write that failed, and remembers a
// Session that stays busy for the repair (repairs). A Session that was released
// stays in memory as a cache the store can always replace.
func (c *claimed) release(ctx context.Context) error {
	if c.over {
		return c.err
	}
	c.over = true
	defer c.feed.done()
	c.err = c.writer.Release(ctx)
	if c.err != nil {
		c.r.noteFailure(c.err, c.writer.Record())
		c.fail()
		return c.err
	}
	c.keep(ctx)
	return nil
}

// fail lets go of a Session whose Writer stopped. The store may still show it
// busy under this Instance, whose Liveness row goes on renewing, so no other
// Instance could take it: the repair releases it again.
func (c *claimed) fail() {
	// [OWNERSHIP] a Record that another Instance holds or that is gone is not ours to give back.
	if lostRace(c.err) {
		c.leave(core.UnloadWhyTakenOver)
		return
	}
	c.r.repairs.mark(c.writer.ID())
	c.leave(core.UnloadWhyFailed)
}

// delete removes the Record, which ends the claim: nothing is left to release.
// A Record that could not be deleted is still held.
func (c *claimed) delete(ctx context.Context) error {
	if c.over {
		return nil
	}
	if err := c.r.store.Records.Delete(ctx, c.writer.ID()); err != nil {
		return storeFailureOf(ctx, err)
	}
	c.over = true
	c.leave(core.UnloadWhyDeleted)
	c.feed.done()
	return nil
}

// agentProfile is the AgentProfile the Session runs now, looked up once.
func (c *claimed) agentProfile(ctx context.Context) (profile.AgentProfile, error) {
	if c.agent == nil {
		agent, err := c.r.agentOf(ctx, c.writer.Record())
		if err != nil {
			return agent, err
		}
		c.agent = &agent
	}
	return *c.agent, nil
}

// keep keeps the released Session in memory: where it lies when it never left
// the cache, else as a new warm copy. A Session whose Agent is not known now
// keeps the AgentProfile of its copy, and one that had none is not kept.
func (c *claimed) keep(ctx context.Context) {
	if c.from != nil && c.r.warm.Get(c.from.ID) == c.from {
		return
	}
	agent, err := c.agentProfile(ctx)
	if err != nil {
		if c.from == nil {
			return
		}
		agent = c.from.Value.agent
	}
	if why := c.r.keepWarm(c.writer, agent); why != "" {
		c.leave(why)
	}
}

// leave says that the Session's copy left memory, when there was one.
func (c *claimed) leave(why core.UnloadWhy) {
	if c.from != nil {
		c.r.warm.Remove(c.from)
		c.r.unloaded(c.from.ID, c.from.Agent, why)
	}
}

// noteFailure publishes the Instance Event for a write of rec that failed: a
// session_fenced when another Instance holds the Claim, and a
// store_write_failed for any other store failure. A write refused because this
// Instance's Liveness row lapsed is reported by liveness_lapsed instead.
func (r *Runner) noteFailure(err error, rec *record.Record) {
	header := sessionHeader(rec.ID())
	switch {
	case lapsed(err):
	case errors.Is(err, store.ErrConflict):
		r.announce(SessionFenced{Header: header, Instance: r.id(), Position: rec.Head() + 1}, agentName(rec))
	case models.IsCode(err, models.CodeStoreFailure):
		r.announce(StoreWriteFailed{Header: header, Code: models.CodeStoreFailure}, agentName(rec))
	}
}

// agentName is the name of the Agent of the Session rec holds.
func agentName(rec *record.Record) string {
	name, _ := rec.Get(metaAgent)
	return name
}

// create writes a new Session's Record as this Runner's Instance, and sends its
// Events to feed. A draining Runner creates one too: creating writes the store
// and activates nothing.
func (r *Runner) create(ctx context.Context, rec *record.Record, feed *feedUse, options ...store.WriterOption) (*store.Writer, error) {
	if err := r.live(ctx); err != nil {
		return nil, err
	}
	name := r.id()
	options = append(options, r.guarded(name), withPublisher(feed.publish))
	writer, err := store.CreateWriter(ctx, r.store.Records, rec, name, options...)
	if errors.Is(err, store.ErrExists) {
		return nil, ErrSessionExists
	}
	if err := r.landed(rec, err); err != nil {
		return nil, storeFailureOf(ctx, err)
	}
	r.endOutdated(ctx, rec.ID(), rec.RecordEpoch())
	return writer, nil
}

// createIdle creates a Session that nothing runs against: it is released in the
// write that creates it.
func (r *Runner) createIdle(ctx context.Context, rec *record.Record) error {
	feed := r.feeds.use(keyOf(rec), agentName(rec))
	defer feed.done()
	_, err := r.create(ctx, rec, feed, store.WithIdle())
	return err
}
