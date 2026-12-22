package harness

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// runOutcome is the settled outcome of one launched Run.
type runOutcome struct {
	response host.RunResponse
	err      error
}

// report is how the Run ended and what its caller is told: its reply, or why it
// did not complete and what it had written by then.
func (o runOutcome) report() (core.RunStatus, string) {
	status, text := o.response.Result.Status, strings.TrimSpace(o.response.FinalText)
	if status == "" && o.err != nil {
		return core.RunStatusFailed, o.err.Error()
	}
	if status == core.RunStatusCompleted || o.response.Result.Error == nil {
		return status, text
	}
	if text != "" {
		text = "\n\nPartial output:\n" + text
	}
	return status, o.response.Result.Error.Message + text
}

// launchHandle tracks one admitted Run's completion and RunID.
type launchHandle struct {
	done  <-chan runOutcome
	runID func() models.RunID
}

// runResources are what a Run acquired before its launch, such as its scope lock
// and its pins, each with what lets go of it.
type runResources struct {
	releases   []func()
	handedOver bool
}

// add keeps the release of what was acquired last.
func (r *runResources) add(release func()) { r.releases = append(r.releases, release) }

// release lets go of everything, the last acquired first.
func (r *runResources) release() {
	for _, release := range slices.Backward(r.releases) {
		release()
	}
}

// handOver returns the release for a new owner to call. rollback does nothing
// from then on.
func (r *runResources) handOver() (release func()) {
	r.handedOver = true
	return r.release
}

// rollback releases everything unless handOver gave it away, and reports whether
// it did. It is for a defer, so an error or a panic leaves nothing held.
func (r *runResources) rollback() bool {
	if r.handedOver {
		return false
	}
	r.release()
	return true
}

// launch runs request in a goroutine under the Harness's context and waits for
// its admission.
func (h *Harness) launch(request host.RunRequest, release func()) error {
	_, err := h.launchWith(request, release, nil)
	return err
}

// launchWith runs request in a goroutine under the Harness's context, which no
// request cancels, and waits for its admission. The Run counts as ended at its
// run_ended, while the admission (and its scope ownership) stays held until the
// Runner releases it after any follow-on Runs settle.
// It owns release and the reservation of the Session from the call on, and lets
// go of both once: also when it fails, as the Runner refused the Run.
func (h *Harness) launchWith(request host.RunRequest, release func(), onEvent func(core.Event)) (*launchHandle, error) {
	h.markLaunched(request.SessionID)
	finish := sync.OnceFunc(func() {
		if release != nil {
			release()
		}
		h.clearAdmission(request.SessionID)
		h.ledger.done()
	})
	task := &launchTask{
		h:        h,
		request:  request,
		lease:    &runLease{release: finish},
		onEvent:  onEvent,
		admitted: make(chan struct{}),
		refused:  make(chan error, 1),
		done:     make(chan runOutcome, 1),
	}
	h.ledger.goRun(task.run)
	select {
	case <-task.admitted:
		return &launchHandle{done: task.done, runID: task.runID}, nil
	case err := <-task.refused:
		return nil, err
	}
}

type launchTask struct {
	h        *Harness
	request  host.RunRequest
	lease    *runLease
	onEvent  func(core.Event)
	admitted chan struct{}
	refused  chan error
	done     chan runOutcome
	once     sync.Once
	started  atomic.Value
}

func (l *launchTask) runID() models.RunID {
	id, _ := l.started.Load().(models.RunID)
	return id
}

func (l *launchTask) end(run models.RunID) {
	l.once.Do(func() { l.h.runEnded(l.request.SessionID, run) })
}

func (l *launchTask) handleEvent(event core.Event) error {
	switch e := event.(type) {
	case core.RunStarted:
		l.started.Store(e.RunID)
		l.h.runStarted(l.request.SessionID, e.RunID)
	case core.RunEnded:
		l.end(e.RunID)
	}
	if l.onEvent != nil {
		l.onEvent(event)
	}
	return nil
}

func (l *launchTask) run() {
	defer close(l.done)
	defer func() {
		// [LIVENESS] a refusal before admission leaves the launch responsible for releasing pins, scope lock, and admission state.
		if rel, ok := l.lease.take(); ok {
			rel()
		}
	}()
	runCtx := context.WithValue(l.h.ctx, runLeaseKey{}, l.lease)
	called := false
	resp, err := l.h.runner.StreamRunAdmitted(runCtx, l.request, func() {
		called = true
		close(l.admitted)
	}, l.handleEvent)
	if called {
		l.h.storeTitle(l.request.SessionID)
		l.done <- runOutcome{response: resp, err: err}
	}
	l.end(l.runID())
	if !called {
		l.refused <- orDefaultError(err, errNotRun)
	}
}

// orDefaultError is err, or fallback when err is nil.
func orDefaultError(err, fallback error) error {
	if err == nil {
		return fallback
	}
	return err
}

// pin calls Config.Pin, and returns a release to call once.
func (h *Harness) pin(id, workspace string) (func(), error) {
	if h.cfg.Pin == nil {
		return func() {}, nil
	}
	release, err := h.cfg.Pin(models.SessionID(id), workspace)
	if err != nil {
		return nil, err
	}
	if release == nil {
		return func() {}, nil
	}
	return release, nil
}

// admitted remembers what an admitted Run changed, and tells the Clients.
func (h *Harness) admitted(id, model, effort string, update map[string]string) {
	h.sessions.update(id, func(f *facts) { applyAdmittedUpdate(f, model, effort, update) })
	h.hub.send(contract.NoticeSessions)
}

func applyAdmittedUpdate(f *facts, model, effort string, update map[string]string) {
	f.model, f.effort, f.ran, f.forked = model, effort, true, false
	if versions, ok := update[contract.SessionVersions]; ok {
		f.versions = versions
	}
	if title, ok := update[contract.SessionTitle]; ok {
		f.title = title
		if f.reported == title {
			f.reported = ""
		}
	}
}
