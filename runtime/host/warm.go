package host

import (
	"context"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/host/internal/warm"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// Defaults of a warm Session (WarmPolicy).
const (
	// defaultWarmTTL is how long an idle Session stays in memory when the life
	// of its prompt cache does not say.
	defaultWarmTTL = 60 * time.Minute
	// defaultIdleLead is how long before its cache expires, or before it
	// leaves memory, an idle Session is compacted: a compaction can take a
	// minute or more, and its Recap should read a warm cache.
	defaultIdleLead = 5 * time.Minute
	// defaultIdleMinTokens is the smallest stretch since the last Checkpoint
	// that an idle Session is compacted for: below it the model call costs
	// more than it saves.
	defaultIdleMinTokens = 20000
	// leadMargin is how many times the lead must fit in what bounds it: the lead
	// is at most the TTL over leadMargin, and the cache retention counts only
	// from leadMargin times the lead.
	leadMargin = 2
)

// WarmPolicy says how long a Session stays in memory after its
// Run, and whether it is compacted while it idles. The zero value is the
// default: as long as the provider keeps its prompt cache, 60 minutes when that
// is not known or too short to wait for, and an idle compaction shortly before.
//
// A warm Session is a cache, never a lock: it holds no Claim while it idles,
// so another Instance can take the Session over, and the copy is dropped. It
// also counts toward Bounds.MaxActiveSessions and is the first thing evicted
// at the limit, longest idle first, without a compaction.
type WarmPolicy struct {
	// TTL is how long an idle Session stays in memory; the clock starts when
	// a Run ends and starts again with the next one. Zero means the Model's
	// CacheRetention when it is at least twice IdleLead, else 60 minutes. A
	// negative TTL keeps no Session warm: each Run loads it and lets it go.
	TTL time.Duration
	// NoIdleCompaction turns off the compaction of an idle Session, the one
	// right after a Run that left it past a ceiling included.
	NoIdleCompaction bool
	// IdleLead is how long before the cache expires, or before the Session
	// leaves memory, the idle compaction runs. Zero means 5 minutes. It
	// is at most half the TTL.
	IdleLead time.Duration
	// IdleMinTokens is the smallest stretch, estimated in tokens, since the
	// last Checkpoint that an idle Session is compacted for. Zero means
	// 20000 tokens; a negative value compacts any stretch.
	IdleMinTokens int
}

// ttl is how long a Session whose provider keeps its prompt cache for
// retention stays in memory.
func (p WarmPolicy) ttl(retention time.Duration) time.Duration {
	switch {
	case p.TTL != 0:
		return p.TTL
	case p.waitsFor(retention):
		return retention
	}
	return defaultWarmTTL
}

// waitsFor says whether the idle compaction can wait for the end of a prompt
// cache kept for retention: one at least twice the lead. With a retention of 5
// minutes less the lead is 0, and the Session would be compacted the moment its
// Run ends, so a user who answers a minute later would pay to write a new
// prefix instead of reading a warm one.
func (p WarmPolicy) waitsFor(retention time.Duration) bool {
	return retention >= leadMargin*p.lead()
}

func (p WarmPolicy) lead() time.Duration {
	if p.IdleLead <= 0 {
		return defaultIdleLead
	}
	return p.IdleLead
}

func (p WarmPolicy) minTokens() int {
	switch {
	case p.IdleMinTokens == 0:
		return defaultIdleMinTokens
	case p.IdleMinTokens < 0:
		return 0
	}
	return p.IdleMinTokens
}

// idleSchedule says when, after a Run ends, the idle compaction runs and why:
// before the prompt cache expires when it can wait for that (waitsFor), or
// before the Session leaves memory, whichever comes first. The lead is at most
// half the TTL, so a short TTL does not compact right after a Run.
func (p WarmPolicy) idleSchedule(retention time.Duration) (after time.Duration, why core.CompactionWhy, on bool) {
	if p.NoIdleCompaction {
		return 0, "", false
	}
	ttl := p.ttl(retention)
	lead := min(p.lead(), ttl/leadMargin)
	after, why = ttl-lead, core.CompactionWhyBeforeUnload
	if p.waitsFor(retention) && retention-lead <= after {
		after, why = retention-lead, core.CompactionWhyBeforeCacheExpires
	}
	return after, why, true
}

// warmCopy is what a warm entry keeps: the Writer that wrote the Session, and
// the Agent it ran with. It holds no Claim.
type warmCopy struct {
	writer *store.Writer
	spec   profile.AgentProfile
}

// WarmSessions reports the idle Sessions this Instance holds in memory.
func (r *Runner) WarmSessions() int { return r.warm.Len() }

// keepWarm keeps the Session writer wrote, released and healthy, in memory for
// the Agent's TTL, and arms its timers. A Writer that failed, a draining or
// closed Runner and a negative TTL keep nothing.
func (r *Runner) keepWarm(writer *store.Writer, spec profile.AgentProfile) {
	retention := spec.Model.Config().Facts.CacheRetention
	ttl := r.warmPolicy.ttl(retention)
	// [DATA-LOSS] a failed Writer's copy may differ from the store and must not serve the next Run.
	if ttl < 0 || writer == nil || writer.Failed() != nil {
		return
	}
	if r.Draining() {
		return
	}
	plan := warm.Plan[*warmCopy]{TTL: ttl, OnExpire: r.expire}
	if after, why, on := r.warmPolicy.idleSchedule(retention); on {
		plan.IdleAfter, plan.OnIdle = after, func(entry *warm.Entry[*warmCopy]) { r.idleCompact(entry, why) }
	}
	if r.warm.Put(writer.ID(), spec.Name, &warmCopy{writer: writer, spec: spec}, plan) == nil {
		return
	}
	r.trimWarm()
}

// trimWarm evicts the longest-idle warm Sessions until the Instance holds no
// more than Bounds.MaxWarmSessions. A Session with an admitted Run is never
// the victim.
func (r *Runner) trimWarm() {
	for {
		victim := r.runs.Victim(r.warm, r.bounds.MaxWarmSessions)
		if victim == nil {
			return
		}
		r.dropEntry(victim, core.UnloadWhyEvicted)
	}
}

// unloaded tells the Instance's subscribers that a Session left memory.
func (r *Runner) unloaded(id, agent string, why core.UnloadWhy) {
	r.notice(core.SessionUnloaded{Header: core.NewHeader(models.SessionID(id), "", 0), Why: why}, agent)
}

// dropAllWarm lets go of every warm copy, with why, canceling any idle
// compaction first. An idle copy holds no Claim, so nothing is released.
func (r *Runner) dropAllWarm(why core.UnloadWhy) {
	for _, entry := range r.warm.Entries() {
		r.dropEntry(entry, why)
	}
}

// dropEntry cancels entry's idle compaction, waits for it to let go of the
// Writer, and drops the copy, if it is still the cached one.
func (r *Runner) dropEntry(entry *warm.Entry[*warmCopy], why core.UnloadWhy) {
	entry.CancelIdle()
	r.recaps.drop(entry.ID)
	if r.warm.Remove(entry) {
		r.unloaded(entry.ID, entry.Agent, why)
	}
}

// expire is the TTL timer: the idle Session leaves memory.
func (r *Runner) expire(entry *warm.Entry[*warmCopy]) { r.dropEntry(entry, core.UnloadWhyTTL) }

// holdWarm is called before a caller takes the Session lock. It cancels an
// idle compaction of the Session, waits for it to finish, and keeps a new one
// from starting until the returned function is called, so a message that
// arrives while the Session compacts is served first and never finds it busy.
func (r *Runner) holdWarm(ctx context.Context, id string) (func(), error) {
	entry := r.warm.Get(id)
	if entry == nil {
		return func() {}, nil
	}
	// The store answers first: a caller it refuses must not cancel the idle
	// compaction of a Session that is not its own.
	if err := r.reachStore(ctx, id); err != nil {
		return nil, err
	}
	return entry.Hold(ctx)
}

// idleCompact is the warm Session's own timer: it compacts the idle Session
// with the compaction a service's timer calls (Runner.Compact with
// min_tokens), shortly before its prompt cache expires or it leaves memory.
// One whose stretch is below the minimum is left alone, with no write.
func (r *Runner) idleCompact(entry *warm.Entry[*warmCopy], why core.CompactionWhy) {
	r.compactWarm(entry, func(rec *record.Record, _ profile.AgentProfile) (core.CompactionWhy, int, bool) {
		minTokens := r.warmPolicy.minTokens()
		return why, minTokens, minTokens == 0 || estimateTokens(rec.Tail()) >= minTokens
	})
}

// compactPastCeiling compacts a warm Session as soon as the call that used it
// lets go of it, when the next Run would compact it before its first call:
// past the soft ceiling, or the ceiling. The end of a Run is when nobody waits
// for the Session. The setting that turns the idle compaction off turns this
// one off too, and the next Run then compacts first. A message cancels it, and
// the Recap it was having written goes to that message's Run (recaps).
func (r *Runner) compactPastCeiling(id string) {
	entry := r.warm.Get(id)
	if entry == nil || r.warmPolicy.NoIdleCompaction {
		r.recaps.drop(id)
		return
	}
	if _, due := pendingCompaction(entry.Value.writer.Record(), entry.Value.spec); !due {
		r.recaps.drop(id)
		return
	}
	go r.compactWarm(entry, func(rec *record.Record, spec profile.AgentProfile) (core.CompactionWhy, int, bool) {
		why, due := pendingCompaction(rec, spec)
		return why, 0, due
	})
}

// pendingCompaction says whether the next Run of the Session rec holds
// compacts it before its first call, and why.
func pendingCompaction(rec *record.Record, spec profile.AgentProfile) (core.CompactionWhy, bool) {
	return compaction.AutoCompact(rec, compactorFor(spec)).PendingFor(models.ModelRequest{})
}

// idleCompaction says, under the Session's lock, whether a warm Session is
// compacted now, why, and the min_tokens of that compaction.
type idleCompaction func(rec *record.Record, spec profile.AgentProfile) (why core.CompactionWhy, minTokens int, ok bool)

// compactWarm compacts the idle Session of entry when decide says so. A caller
// that needs the Session cancels it (holdWarm) and is served first. A Session
// whose Record another Instance wrote is dropped instead. A compaction that
// cannot be written leaves the copy ahead of the store, so the copy is dropped
// and the next Run loads the Session again.
func (r *Runner) compactWarm(entry *warm.Entry[*warmCopy], decide idleCompaction) {
	ctx, end, ok := entry.BeginIdle()
	if !ok {
		return
	}
	defer end()
	// Never wait for the Session: whoever holds it is using it.
	if err := r.locks.tryAcquire(entry.ID); err != nil {
		return
	}
	defer r.locks.release(entry.ID)
	r.compactIdleLocked(ctx, entry, decide)
}

// compactIdleLocked is compactWarm once it holds the Session's lock: check
// that the copy is still the Session's, resume its Writer, compact, release.
func (r *Runner) compactIdleLocked(ctx context.Context, entry *warm.Entry[*warmCopy], decide idleCompaction) {
	if r.warm.Get(entry.ID) != entry || ctx.Err() != nil {
		return
	}
	kept := entry.Value
	writer := kept.writer
	if r.dropStaleIdle(ctx, entry, writer) {
		return
	}
	rec := writer.Record()
	// The profile may have been replaced since the Session went idle.
	spec := kept.spec
	if current, err := r.agentOf(ctx, rec); err == nil {
		spec = current
	}
	why, minTokens, ok := decide(rec, spec)
	if !ok {
		return
	}
	if !r.resumeIdle(ctx, entry, writer) {
		return
	}
	if ctx.Err() != nil {
		// [CONTRACT] a caller arrived while resuming the Writer; release
		// cleanly without emitting a zero-work canceled compaction.
		r.releaseIdle(ctx, entry, writer)
		return
	}
	compactor := compactorFor(spec)
	if why == core.CompactionWhyPastCeiling || why == core.CompactionWhyPastSoftCeiling {
		// The next Run would make this compaction itself, so it can use the Recap.
		compactor = r.recaps.carry(compactor, rec)
	}
	compactOpts := []compaction.CompactOption{compaction.WithCompactionWhy(why), compaction.WithRecapContext(r.recapContext(spec, rec))}
	// The result needs no report: the compaction's Events say what it did.
	_, _ = compaction.Compact(ctx, rec, compactor, compaction.CompactConfig{MinTokens: minTokens}, compactOpts...)
	r.releaseIdle(ctx, entry, writer)
}

// dropStaleIdle drops the warm copy when another Instance wrote the Record or
// the store cannot say, and reports whether it is stale.
func (r *Runner) dropStaleIdle(ctx context.Context, entry *warm.Entry[*warmCopy], writer *store.Writer) bool {
	if stale, err := writer.Stale(ctx); err != nil || stale {
		if ctx.Err() == nil && r.warm.Remove(entry) {
			r.unloaded(entry.ID, entry.Agent, core.UnloadWhyTakenOver)
		}
		return true
	}
	return false
}

// resumeIdle resumes the entry's Writer. When it cannot, it drops the copy and
// reports false.
func (r *Runner) resumeIdle(ctx context.Context, entry *warm.Entry[*warmCopy], writer *store.Writer) bool {
	err := resume(ctx, writer)
	if err == nil {
		return true
	}
	if !lostRace(err) {
		r.settle(writer, err)
	}
	if r.warm.Remove(entry) {
		reason := core.UnloadWhyFailed
		if lostRace(err) {
			reason = core.UnloadWhyTakenOver
		}
		r.noteFailure(err, entry.ID, entry.Agent)
		r.unloaded(entry.ID, entry.Agent, reason)
	}
	return false
}

// releaseIdle saves and releases the entry's Writer, and drops the copy when
// that failed.
func (r *Runner) releaseIdle(ctx context.Context, entry *warm.Entry[*warmCopy], writer *store.Writer) {
	saveCtx, cancelSave := persistContext(ctx)
	releaseErr := r.releaseWriter(saveCtx, writer)
	cancelSave()
	if releaseErr != nil || writer.Failed() != nil {
		r.noteFailure(releaseErr, entry.ID, entry.Agent)
		if r.warm.Remove(entry) {
			r.unloaded(entry.ID, entry.Agent, core.UnloadWhyFailed)
		}
	}
}
