package host

import (
	"context"
	"reflect"

	"github.com/jinhuang712/gotato/models"
)

// liveRun returns the Run going on this Instance for a Session that has a live
// Session to take a message, waiting for a Run that is still loading its
// Session to have one. It returns nil when no Run is going here.
//
// Before it returns a Run, it reads the Session's Record with the request's
// ctx (reachStore).
func (r *Runner) liveRun(ctx context.Context, sessionID string) (*runHandle, error) {
	handle, err := r.findLiveRun(ctx, sessionID)
	if err != nil || handle == nil {
		return nil, err
	}
	if err := r.reachStore(ctx, sessionID); err != nil {
		return nil, err
	}
	if handle.view().live != nil {
		return handle, nil
	}
	// The Run ended during the read, and another may be going.
	return r.findLiveRun(ctx, sessionID)
}

// runHere is liveRun for a call that needs a Run: with none going here it
// answers not_writer when another live Instance has one, and ErrNoRun when no
// Instance has.
func (r *Runner) runHere(ctx context.Context, sessionID string) (*runHandle, error) {
	handle, err := r.liveRun(ctx, sessionID)
	if err != nil || handle != nil {
		return handle, err
	}
	return nil, r.noRunHere(ctx, sessionID)
}

// noRunHere is the answer to a call that needs a Run when none goes here:
// not_writer when another live Instance has one, else ErrNoRun.
func (r *Runner) noRunHere(ctx context.Context, sessionID string) error {
	if err := r.checkWriter(ctx, sessionID); err != nil {
		return err
	}
	return ErrNoRun
}

// findLiveRun returns the Run of the Session here that has a live Session, or
// waits for the first to have one. It returns nil when none is to come.
func (r *Runner) findLiveRun(ctx context.Context, sessionID string) (*runHandle, error) {
	for {
		live, coming := liveOrComing(r.runs.Of(sessionID))
		if live != nil || len(coming) == 0 {
			return live, nil
		}
		// The Runs that wait for the Session take it in turn, and the one that is
		// first here may be the last to: a Run that follows another waits behind
		// those that waited before it.
		if err := awaitAny(ctx, coming...); err != nil {
			return nil, err
		}
	}
}

func liveOrComing(handles []*runHandle) (live *runHandle, coming []<-chan struct{}) {
	for _, handle := range handles {
		view := handle.view()
		if view.live != nil {
			return handle, nil
		}
		if view.coming {
			coming = append(coming, view.changed)
		}
	}
	return nil, coming
}

// awaitAny blocks until one of changes closes, or ctx ends.
func awaitAny(ctx context.Context, changes ...<-chan struct{}) error {
	cases := make([]reflect.SelectCase, 0, len(changes)+1)
	for _, change := range append(changes, ctx.Done()) {
		cases = append(cases, reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(change)})
	}
	if chosen, _, _ := reflect.Select(cases); chosen == len(changes) {
		return ctx.Err()
	}
	return nil
}

// gone reports a live Session that has no Run to take a message any more.
func gone(err error) bool {
	return models.IsCode(err, models.CodeSessionClosing) || models.IsCode(err, models.CodeSessionClosed) || models.IsCode(err, models.CodeInvalidState)
}
