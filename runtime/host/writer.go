package host

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/store"
)

// The keys of what a refusal tells its caller in Details.
const (
	detailWriter       = "writer"
	detailRetryAfterMS = "retry_after_ms"
)

// notWriter answers a message for a Run that another Instance writes. It was
// not run, and a retry at the writer may succeed. The address is the writer's
// advertised one, absent when it advertises none.
func notWriter(instance, address string) *models.RuntimeError {
	e := errorOf(CodeNotWriter, "host: the session's run is going on another instance")
	e.Details = map[string]string{"writer_instance": instance}
	if address != "" {
		e.Details[detailWriter] = address
		e.Message += " (" + address + ")"
	}
	return e
}

// WriterOf returns the advertised address in a not_writer error, and whether
// err is one. The address is empty when the writer advertises none.
func WriterOf(err error) (address string, ok bool) {
	runtimeErr, ok := errors.AsType[*models.RuntimeError](err)
	if !ok || runtimeErr.Code != CodeNotWriter {
		return "", false
	}
	return runtimeErr.Details[detailWriter], true
}

// RetryAfterOf returns how long to wait before the request that err refused is
// worth sending again, and whether err says so. A Session that runs on another
// Instance is refused with such a wait.
func RetryAfterOf(err error) (wait time.Duration, ok bool) {
	runtimeErr, ok := errors.AsType[*models.RuntimeError](err)
	if !ok {
		return 0, false
	}
	ms, parseErr := strconv.ParseInt(runtimeErr.Details[detailRetryAfterMS], 10, 64)
	if parseErr != nil || ms <= 0 {
		return 0, false
	}
	return time.Duration(ms) * time.Millisecond, true
}

// reachStore makes one cheap read of the Session's Record with the request's
// ctx, so that a call which acts on a Run in memory goes through the store
// like every other request. A store wrapper that refuses the caller answers
// here, and the error is returned as it is.
func (r *Runner) reachStore(ctx context.Context, sessionID string) error {
	// An after position past any Record's end reads no Entries.
	_, err := r.store.Records.Log(ctx, sessionID, math.MaxInt64, 1)
	return storeFailureOf(ctx, err)
}

// checkWriter answers not_writer when another live Instance has a Run going on
// the Session. A Session that is idle, or whose writer is gone, or that does
// not exist, is for the caller to run, take over, or find missing.
func (r *Runner) checkWriter(ctx context.Context, sessionID string) error {
	entry := r.warm.Get(sessionID)
	if entry != nil {
		// A warm copy that is current says no other Instance has written since.
		if stale, err := entry.Value.writer.Stale(ctx); err == nil && !stale {
			return nil
		}
	}
	rec, err := store.Open(ctx, r.store.Records, sessionID)
	if err != nil {
		return storeFailureOf(ctx, err)
	}
	claim, busy := rec.Holder()
	if !busy || claim.Instance == "" || claim.Instance == r.id() {
		return nil
	}
	state, err := r.store.Liveness.Instance(ctx, claim.Instance)
	if err != nil {
		return storeFailureOf(ctx, err)
	}
	if !state.Alive {
		return nil
	}
	r.notice(RunRejected{Header: core.NewHeader(models.SessionID(sessionID), "", 0), Why: "not_writer"}, "")
	return notWriter(claim.Instance, state.Address)
}
