package host

import (
	"context"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host/internal/clock"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// makeSession makes the Session of a Run that names none, in memory:
// openSession stores it once the Run holds its lock.
func (st *runState) makeSession(ctx context.Context) error {
	if st.request.SkipSave {
		st.makeUnsavedSession()
		return nil
	}
	fresh, agent, err := st.r.newSession(ctx, st.request.Agent, st.task, st.request.Metadata)
	if err != nil {
		return err
	}
	st.s, st.agent = fresh, &agent
	st.feed = st.r.feeds.use(keyOf(fresh), agent.Name)
	return nil
}

// makeUnsavedSession makes the in-memory Session of a Run that saves nothing.
func (st *runState) makeUnsavedSession() {
	st.s = record.New()
	setAll(st.s, st.request.Metadata)
	if st.task != nil {
		st.s.Set(metaTask, st.task.snapshot)
	}
	st.feed = ownFeed()
}

// watch has the Run's stream follow feed, up to the RunEnded of the Run.
func (st *runState) watch(ctx context.Context, feed *core.Feed) error {
	return st.stream.follow(ctx, feed, st.track.ends)
}

// openSession opens the Session of the Run, under its lock: one that is stored,
// or the one that the Run made.
func (st *runState) openSession(ctx, runCtx context.Context) error {
	if st.request.SessionID != "" {
		return st.openStored(ctx, runCtx)
	}
	// The stream starts first, so its first Event is the session_created that
	// the Run causes.
	if err := st.watch(ctx, st.feed.Feed); err != nil || st.request.SkipSave {
		return err
	}
	return st.createSession(runCtx)
}

// createSession stores the Session that the Run made, and claims it with the
// same write.
func (st *runState) createSession(runCtx context.Context) error {
	r := st.r
	writer, err := r.create(runCtx, st.s, st.feed)
	var stats store.WriteStats
	if writer != nil {
		stats = writer.Stats()
	}
	r.announce(savedEvent(st.sessionID, "", st.s.Len(), stats, err), st.agent.Name)
	if err != nil {
		return err
	}
	st.held = &claimed{r: r, writer: writer, feed: st.feed, before: stats, agent: st.agent}
	return nil
}

// openStored opens an existing Session once, under the lock: another Run may
// have saved it meanwhile, and a Session deleted in between must not be
// resurrected from a stale copy. A Run writes as this Instance: it claims the
// Session, and a stale writer is fenced. The Run's stream starts with the
// claim.
func (st *runState) openStored(ctx, runCtx context.Context) error {
	r, began := st.r, st.r.clock.Now()
	var err error
	if st.request.SkipSave {
		err = st.readSession(ctx, runCtx)
	} else {
		st.held, err = r.claim(runCtx, st.sessionID, func(feed *core.Feed) error { return st.watch(ctx, feed) })
	}
	took := clock.Since(r.clock, began)
	if err != nil {
		r.announce(loadedEvent(st.sessionID, 0, took, err), st.request.Agent)
		return err
	}
	if st.held != nil {
		st.s, st.feed, took = st.held.writer.Record(), st.held.feed, st.held.writer.Stats().Load
		if st.held.from != nil {
			// A warm copy served the Run: the Session was not loaded.
			return nil
		}
	}
	r.announce(loadedEvent(st.sessionID, st.s.Len(), took, nil), agentName(st.s))
	return nil
}

// readSession loads the Session of a Run that saves nothing.
func (st *runState) readSession(ctx, runCtx context.Context) error {
	st.feed = ownFeed()
	if err := st.watch(ctx, st.feed.Feed); err != nil {
		return err
	}
	var err error
	st.s, err = store.Open(runCtx, st.r.store.Records, st.sessionID)
	return storeFailureOf(runCtx, err)
}

// resolveAgent finds the AgentProfile of the Run: the one the Run built its new
// Session from, else the request's, else the Session's (as its TaskSpec narrows
// it). It is resolved before the Update is applied, so a Run that is refused for
// its profile writes nothing but its claim.
func (st *runState) resolveAgent(ctx context.Context) error {
	if st.agent == nil {
		agent, err := st.findAgent(ctx)
		if err != nil {
			return err
		}
		st.agent = &agent
	}
	setLabel(st.feed.Feed, st.agent.Name)
	if st.held != nil {
		st.held.agent = st.agent
	}
	return nil
}

func (st *runState) findAgent(ctx context.Context) (profile.AgentProfile, error) {
	r, request := st.r, st.request
	switch {
	case st.task != nil:
		return r.narrowed(ctx, st.task.spec)
	case request.Agent != "":
		if _, task := st.s.Get(metaTask); task {
			// [CONTRACT] a Session opened for a TaskSpec keeps its AgentProfile: the snapshot narrows that one alone.
			return profile.AgentProfile{}, models.ErrorOf(models.CodeInvalidArgument, "host: a Session opened for a TaskSpec keeps its AgentProfile")
		}
		return r.agentNamed(ctx, request.Agent)
	}
	return r.agentOf(ctx, st.s)
}

// applyUpdate writes the request's Update and the AgentProfile's name into the
// Session's metadata.
func (st *runState) applyUpdate() {
	setAll(st.s, st.request.Update)
	st.s.Set(metaAgent, st.agent.Name)
	if st.agent.ModelName != "" {
		st.s.Set(metaModel, st.agent.ModelName)
	}
}
