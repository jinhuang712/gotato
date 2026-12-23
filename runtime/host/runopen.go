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

// makeSession makes the Session of a Run that names none: a Record that is
// created and claimed, or one in memory for a Run that is not saved. The Run's
// stream starts before the Session is created, so its first Event is the
// session_created that the Run caused.
func (st *runState) makeSession(ctx, runCtx context.Context) error {
	if st.request.SkipSave {
		st.makeUnsavedSession()
		return st.watch(ctx, st.feed.Feed)
	}
	r := st.r
	fresh, spec, err := r.newSession(ctx, st.request.Agent, st.request.task, st.request.Metadata)
	if err != nil {
		return err
	}
	st.spec = &spec
	st.feed = r.feeds.use(keyOf(fresh), spec.Name)
	if err := st.watch(ctx, st.feed.Feed); err != nil {
		return err
	}
	writer, err := r.create(runCtx, fresh, st.feed)
	var stats store.WriteStats
	if writer != nil {
		stats = writer.Stats()
	}
	r.notice(savedEvent(fresh.ID(), "", fresh.Len(), stats, err), spec.Name)
	if err != nil {
		return err
	}
	st.s, st.held = fresh, &claimed{r: r, writer: writer, feed: st.feed, before: stats, spec: &spec}
	return nil
}

// makeUnsavedSession makes the in-memory Session of a Run that saves nothing.
func (st *runState) makeUnsavedSession() {
	st.s = record.New()
	setAll(st.s, st.request.Metadata)
	if st.request.task != nil {
		st.s.Set(metaTask, st.request.task.snapshot)
	}
	st.feed = ownFeed()
}

// watch has the Run's stream follow feed, up to the RunEnded of the Run.
func (st *runState) watch(ctx context.Context, feed *core.Feed) error {
	return st.stream.follow(ctx, feed, st.track.ends)
}

// openSession opens an existing Session once, under the lock: another Run may
// have saved it meanwhile, and a Session deleted in between must not be
// resurrected from a stale copy. A Run writes as this Instance: it claims the
// Session, and a stale writer is fenced. A Run that made its Session has nothing
// to open. The Run's stream starts with the claim.
func (st *runState) openSession(ctx, runCtx context.Context) error {
	if st.s != nil {
		return nil
	}
	r, began := st.r, st.r.clock.Now()
	var err error
	if st.request.SkipSave {
		err = st.readSession(ctx, runCtx)
	} else {
		st.held, err = r.claim(runCtx, st.sessionID, func(feed *core.Feed) error { return st.watch(ctx, feed) })
	}
	took := clock.Since(r.clock, began)
	if err != nil {
		r.notice(loadedEvent(st.sessionID, 0, took, err), st.request.Agent)
		return err
	}
	if st.held != nil {
		st.s, st.feed, took = st.held.writer.Record(), st.held.feed, st.held.writer.Stats().Load
		if st.held.from != nil {
			// A warm copy served the Run: the Session was not loaded.
			return nil
		}
	}
	r.notice(loadedEvent(st.sessionID, st.s.Len(), took, nil), agentName(st.s))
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
	if st.spec == nil {
		spec, err := st.findAgent(ctx)
		if err != nil {
			return err
		}
		st.spec = &spec
	}
	setLabel(st.feed.Feed, st.spec.Name)
	if st.held != nil {
		st.held.spec = st.spec
	}
	return nil
}

func (st *runState) findAgent(ctx context.Context) (profile.AgentProfile, error) {
	r, request := st.r, st.request
	switch {
	case request.task != nil:
		return r.resolveNarrowed(ctx, request.task)
	case request.Agent != "":
		if _, task := st.s.Get(metaTask); task {
			// [CONTRACT] a Session opened for a TaskSpec keeps its AgentProfile: the snapshot narrows that one alone.
			return profile.AgentProfile{}, notRunError(models.ErrorOf(models.CodeInvalidArgument, "host: a Session opened for a TaskSpec keeps its AgentProfile"))
		}
		return r.agentNamed(ctx, request.Agent)
	}
	return r.agentOf(ctx, st.s)
}

// applyUpdate writes the request's Update and the AgentProfile's name into the
// Session's metadata.
func (st *runState) applyUpdate() {
	setAll(st.s, st.request.Update)
	st.s.Set(metaAgent, st.spec.Name)
	if st.spec.ModelName != "" {
		st.s.Set(metaModel, st.spec.ModelName)
	}
}
