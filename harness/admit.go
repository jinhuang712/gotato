package harness

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// admitGate evaluates an optional caller-supplied host.Admitter with the
// caller's HTTP context before a Run mutates the Record (such as rewinding via
// goBack) and outside the Runner's internal run-table mutex so an Admitter may
// safely inspect Harness state such as h.Workspace without lock inversion.
type admitGate struct {
	inner    host.Admitter
	mu       sync.Mutex
	runs     int
	sessions map[string]int
}

func newAdmitGate(inner host.Admitter) *admitGate {
	return &admitGate{inner: inner, sessions: map[string]int{}}
}

func (g *admitGate) validate() error {
	if g.inner == nil {
		return nil
	}
	if v, ok := g.inner.(interface{ Validate() error }); ok {
		return v.Validate()
	}
	return nil
}

func (g *admitGate) admit(ctx context.Context, runner *host.Runner, sessionID, agent string) (func(), error) {
	if g.inner == nil {
		return func() {}, nil
	}
	g.mu.Lock()
	load := host.Load{
		ActiveRuns:     max(g.runs, runner.ActiveRuns()),
		ActiveSessions: max(len(g.sessions), runner.ActiveSessions()),
		WarmSessions:   runner.WarmSessions(),
	}
	release, err := callAdmitter(ctx, g.inner, host.Admission{SessionID: sessionID, Agent: agent}, load)
	if err != nil {
		g.mu.Unlock()
		return nil, wrapAdmitRefusal(err)
	}
	g.runs++
	g.sessions[sessionID]++
	g.mu.Unlock()

	return sync.OnceFunc(func() {
		if release != nil {
			release()
		}
		g.mu.Lock()
		g.runs--
		if g.sessions[sessionID] <= 1 {
			delete(g.sessions, sessionID)
		} else {
			g.sessions[sessionID]--
		}
		g.mu.Unlock()
	}), nil
}

func callAdmitter(ctx context.Context, admitter host.Admitter, admission host.Admission, load host.Load) (release func(), err error) {
	defer func() {
		// [LIVENESS] the caller holds the lock of the gate, which a panic would leave locked.
		if p := recover(); p != nil {
			release, err = nil, fmt.Errorf("harness: the admitter panicked: %v", p)
		}
	}()
	return admitter.Admit(ctx, admission, load)
}

// wrapAdmitRefusal is the refusal err of an Admitter as a Client sees it.
// [FAILURE-CLASS] an Admitter is asked before anything is written, so its refusal says NotRun.
func wrapAdmitRefusal(err error) error {
	if rt, ok := errors.AsType[*models.RuntimeError](err); ok {
		if rt.NotRun {
			return err
		}
		copied := *rt
		copied.NotRun, copied.Cause = true, err
		return &copied
	}
	return &models.RuntimeError{
		Code:    models.CodeLimitExceeded,
		Message: err.Error(),
		Cause:   err,
		NotRun:  true,
	}
}
