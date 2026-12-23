package host

import (
	"context"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
)

// CreateSessionRequest is the one way to make a Session. The Session starts
// with the history in Messages and the Agent it names (or the TaskSpec it is
// opened for). Its instruction, its ceiling and its Tools are never the caller's
// to set: they are its Agent's, as a TaskSpec narrows them.
type CreateSessionRequest struct {
	// Agent names the AgentProfile the Session runs. Empty means the default
	// (Config.DefaultAgent). It excludes Task and TaskSpec.
	Agent string
	// Task names a registered TaskSpec (profile.Registry). The Session is of
	// the TaskSpec's AgentProfile, narrowed as the TaskSpec says, with the
	// TaskSpec's Background after the instruction, and the Record keeps the
	// TaskSpec as it was: exactly the Session RunRequest.Task opens. Run it by
	// its ID like any other; a caller-chosen ID makes this call the point to
	// retry by. It excludes TaskSpec and Agent.
	Task string
	// TaskSpec is a TaskSpec the request carries, opened as Task is. It excludes
	// Task and Agent. It must only narrow its AgentProfile
	// (profile.TaskSpec.Narrow).
	TaskSpec *profile.TaskSpec
	// ID is the new Session's ID. Empty generates one. An ID that is taken fails
	// with ErrSessionExists: the store's Create is the check, so two concurrent
	// creates of the same ID cannot both succeed, also on two Instances.
	ID string
	// CacheKey overrides the default per-Session prompt cache key when
	// non-empty, allowing related Sessions that share an identical static
	// prefix to hit the same provider prompt cache bucket.
	CacheKey string
	// Metadata is the caller's own. A key under ReservedPrefix fails the request
	// with ErrReservedKey, before anything is written.
	Metadata map[string]string
	// Messages is the history the Session starts with.
	Messages []models.Message
}

// validate refuses a request that breaks a contract, before anything is read.
func (request CreateSessionRequest) validate() error {
	switch {
	case request.ID != "" && strings.TrimSpace(request.ID) == "":
		return models.ErrorOf(models.CodeInvalidArgument, "host: session ID is blank")
	case request.CacheKey != "" && strings.TrimSpace(request.CacheKey) == "":
		return models.ErrorOf(models.CodeInvalidArgument, "host: cache key is blank")
	}
	return refuseReserved(request.Metadata)
}

// CreateSession creates and saves a Session bound to an Agent, and returns its
// listing columns: a value, so what a caller holds is never mistaken for the
// stored Record, which only the Runner writes. Read the Record with Record.
func (r *Runner) CreateSession(ctx context.Context, request CreateSessionRequest) (record.Info, error) {
	if err := request.validate(); err != nil {
		return record.Info{}, err
	}
	task, err := r.resolveTask(ctx, request.Task, request.TaskSpec, request.Agent)
	if err != nil {
		return record.Info{}, err
	}
	var options []record.Option
	if request.ID != "" {
		options = append(options, record.WithID(request.ID))
	}
	if len(request.Messages) > 0 {
		options = append(options, record.WithMessages(request.Messages...))
	}
	s, _, err := r.newSession(ctx, request.Agent, task, request.Metadata, options...)
	if err != nil {
		return record.Info{}, err
	}
	if request.CacheKey != "" {
		s.Set(metaCacheKey, request.CacheKey)
	}
	if err := r.createIdle(ctx, s); err != nil {
		return record.Info{}, err
	}
	return s.Info(), nil
}

// newSession builds a Session bound to an AgentProfile, without saving it: the
// one called name, or the default; and, for a Run of a TaskSpec, the TaskSpec's
// own AgentProfile as the TaskSpec narrows it, with the TaskSpec kept in the
// Session's metadata. A profile that is not there fails before the Session
// exists.
func (r *Runner) newSession(ctx context.Context, name string, task *taskRun, metadata map[string]string, options ...record.Option) (*record.Record, profile.AgentProfile, error) {
	var agent profile.AgentProfile
	var err error
	if task != nil {
		agent, err = r.narrowed(ctx, task.spec)
	} else {
		agent, err = r.agentNamed(ctx, name)
	}
	if err != nil {
		return nil, profile.AgentProfile{}, err
	}
	s := record.New(options...)
	setAll(s, metadata)
	s.Set(metaAgent, agent.Name)
	if task != nil {
		s.Set(metaTask, task.snapshot)
	}
	return s, agent, nil
}

// DeleteSession removes a Session under the Session lock, so a Run in flight
// is never resurrected by a delete or vice versa. A Run going on this Instance
// makes it busy, as for any other change; a Run going on another live Instance
// is not deleted from under it: the call returns not_writer (NotRun,
// Retryable) with the writer's advertised address, as Send does. A Session
// whose writer is gone is deleted.
//
// The store's Delete is not conditional, so the delete claims the Session
// first, as a Run does. An Instance that starts a Run after the look at the
// writer either wins the claim, and the delete is refused as busy, or loses it.
func (r *Runner) DeleteSession(ctx context.Context, sessionID string) error {
	if err := r.checkWriter(ctx, sessionID); err != nil {
		return err
	}
	return r.withClaim(ctx, sessionID, r.bounds.Queue, func(c *claimed) error {
		if err := c.delete(ctx); err != nil {
			return err
		}
		r.announce(SessionDeleted{Header: sessionHeader(sessionID)}, "")
		r.endOutdated(ctx, sessionID, "")
		return nil
	})
}

// AbortOption configures AbortSession.
type AbortOption func(*abortConfig)

type abortConfig struct {
	runID models.RunID
}

// AbortRun names the Run that AbortSession is to stop. A call that names a Run
// stops only that Run: when the Run is over already, or is not the one going on
// the Session, nothing is stopped and the call returns ErrNoRun, which for a
// named Run means "already stopped, safe to ignore". A caller that repeats an
// abort whose answer it lost passes the Run's ID (RunResponse.Result.RunID, or
// the run_started Event), so the repeat can never stop the Run that follows.
func AbortRun(id models.RunID) AbortOption {
	return func(c *abortConfig) { c.runID = id }
}

// AbortSession stops the Run in flight on a Session: everything in flight is
// canceled through its context, and the Run settles as canceled with every
// Turn it committed. It is the Stop of the messages a Run takes (Send).
//
// A Run going on another live Instance is not stopped from here: the call
// returns not_writer (NotRun, Retryable) with the writer's advertised address,
// as Send does. With no Run going anywhere it returns ErrNoRun, and for a
// Session the store does not know (or refuses the caller), not_found.
//
// The call names a Session, so a repeat of an abort whose answer was lost
// stops whatever Run is going now, which may be the next one. A caller that
// retries passes AbortRun with the Run's ID: only that Run is stopped, and a
// Run that is over already is ErrNoRun, which then means "already stopped".
func (r *Runner) AbortSession(ctx context.Context, sessionID string, opts ...AbortOption) error {
	var config abortConfig
	for _, option := range opts {
		if option != nil {
			option(&config)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	handles := r.runs.Of(sessionID)
	// The store answers first, whatever stage the Run is in (waiting, loading,
	// building or live), so that a caller the store refuses cannot stop a Run
	// at a stage where nothing was read yet.
	if len(handles) > 0 {
		if err := r.reachStore(ctx, sessionID); err != nil {
			return err
		}
	}
	if r.stopHere(sessionID, config.runID) {
		return nil
	}
	return r.noRunHere(ctx, sessionID)
}

// stopHere stops the started Run of the Session on this Instance, or the oldest
// Run still waiting for its lock when none has started. With runID it stops that
// Run only, and nothing when it is not going here.
func (r *Runner) stopHere(sessionID string, runID models.RunID) bool {
	handles := r.runs.Of(sessionID)
	if runID != "" {
		return slices.ContainsFunc(handles, func(handle *runHandle) bool { return handle.stopRun(runID) })
	}
	if len(handles) == 0 {
		return false
	}
	chosen := handles[0]
	if i := slices.IndexFunc(handles, (*runHandle).going); i >= 0 {
		chosen = handles[i]
	}
	chosen.stop()
	return true
}
