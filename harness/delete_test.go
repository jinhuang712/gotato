package harness

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/schedule"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// isSessionDelete distinguishes whole-Session DELETE from sub-resource DELETE,
// and GET RouteSession returns full LastRun/LastReply parity with listSessions.
func TestSessionDeleteMatchAndGetSessionLastReply(t *testing.T) {
	t.Parallel()
	if !isSessionDelete(httptest.NewRequest(http.MethodDelete, "/v1/sessions/s1", http.NoBody)) {
		t.Error("isSessionDelete rejected DELETE /v1/sessions/s1")
	}
	if isSessionDelete(httptest.NewRequest(http.MethodDelete, "/daemon/v1/sessions/s1/messages/m1", http.NoBody)) {
		t.Error("isSessionDelete matched message withdrawal DELETE")
	}
	if isSessionDelete(httptest.NewRequest(http.MethodGet, "/v1/sessions/s1", http.NoBody)) {
		t.Error("isSessionDelete matched GET")
	}

	r := newRig(t, testkit.NewFakeModel(testkit.Text("final reply text")), nil)
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "hello"}, 1)

	var got contract.SessionInfo
	if code := r.do(http.MethodGet, path(contract.RouteSession, s.ID), nil, &got); code != http.StatusOK {
		t.Fatalf("GET session = %d, want 200", code)
	}
	if got.Last == nil || got.Last.Reply != "final reply text" || got.Last.Status != string(core.RunStatusCompleted) {
		t.Fatalf("GET session Last = %+v, want completed reply %q", got.Last, "final reply text")
	}
}

// endingRig serves a Session whose first Run has stored its run_ended, while
// the Harness still holds its admission until release is called. edit may
// change its Config.
func endingRig(t *testing.T, edit func(*testConfig)) (r *rig, id string, release func()) {
	t.Helper()
	ending, letGo := make(chan struct{}), make(chan struct{})
	ends := sync.OnceFunc(func() { close(ending) })
	release = sync.OnceFunc(func() { close(letGo) })
	r = newRig(t, testkit.NewFakeModel(testkit.Text("done"), testkit.Text("done again")), func(cfg *testConfig) {
		cfg.Admitter = funcAdmitter(func(context.Context, host.Admission, host.Load) (func(), error) {
			return func() {
				ends()
				<-letGo
			}, nil
		})
		if edit != nil {
			edit(cfg)
		}
	})
	// The rig closes only once its Runs are over, so the Run is let go before that.
	t.Cleanup(release)
	id = r.create(t.TempDir()).ID
	if status, code := r.prompt(id, contract.Prompt{Text: "go"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	select {
	case <-ending:
	case <-time.After(testkit.HangLimit):
		t.Fatal("timed out waiting for the Run to end")
	}
	return r, id, release
}

// serveDelete deletes the Session in the handler itself, under ctx, and sends
// the status once the handler returned.
func (r *rig) serveDelete(ctx context.Context, id string) <-chan int {
	status := make(chan int, 1)
	request := httptest.NewRequest(http.MethodDelete, path(contract.RuntimeRouteSession, id), http.NoBody).WithContext(ctx)
	go func() {
		answer := httptest.NewRecorder()
		r.h.Handler().ServeHTTP(answer, request)
		status <- answer.Code
	}()
	return status
}

// answersCanceled fails unless the handler of a canceled request returns with 408.
func answersCanceled(t *testing.T, status <-chan int) {
	t.Helper()
	select {
	case code := <-status:
		if code != http.StatusRequestTimeout {
			t.Fatalf("canceled delete = %d, want 408", code)
		}
	case <-time.After(testkit.HangLimit):
		t.Fatal("timed out waiting for the canceled delete to return")
	}
}

// A Client that saw a Run end may delete the Session at once: the delete waits
// for what the Harness still releases, and is not refused as busy.
func TestDeleteWaitsForARunThatEnded(t *testing.T) {
	t.Parallel()
	r, id, release := endingRig(t, nil)
	var released atomic.Bool
	time.AfterFunc(20*time.Millisecond, func() {
		released.Store(true)
		release()
	})
	if code := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, id), nil, nil); code != http.StatusOK {
		t.Fatalf("delete right after the Run ended = %d, want 200", code)
	}
	if !released.Load() {
		t.Fatal("the delete was answered before the ended Run was released")
	}
	if code := r.do(http.MethodGet, path(contract.RouteSession, id), nil, nil); code != http.StatusNotFound {
		t.Fatalf("GET deleted session = %d, want 404", code)
	}
}

// Deleting a Session while a Run (or follow-on Run) is still active is refused
// as busy, and canceling a delete while it waits, for an ending Run or for the
// Session's lock, aborts it without deleting anything.
func TestDeleteRefusesActiveRunAndStopsOnCancel(t *testing.T) {
	t.Parallel()
	for name, run := range map[string]func(*testing.T){
		"active run":                    deleteDuringARun,
		"follow-on run":                 deleteDuringAFollowOnRun,
		"canceled while waiting":        deleteCanceledWhileWaiting,
		"canceled while locked":         deleteCanceledWhileLocked,
		"canceled before it is refused": deleteCanceledDuringAReservation,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run(t)
		})
	}
}

func deleteDuringARun(t *testing.T) {
	t.Helper()
	g := newGates(answer("done"))
	r := newRig(t, nil, withModel(g.model()))
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hold"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the model call", func() bool { return g.count() == 1 })
	var body errorBody
	if code := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, s.ID), nil, &body); code != http.StatusConflict || body.Code != string(models.CodeBusy) {
		t.Fatalf("delete during active Run = %d %+v, want 409 busy", code, body)
	}
	g.open(0)
	testkit.Eventually(t, "run settled", func() bool { return !r.h.isRunning(s.ID) && !r.h.isAdmitted(s.ID) })
}

func deleteDuringAFollowOnRun(t *testing.T) {
	t.Helper()
	g := newGates(refuse(), answer("follow-done"))
	r := newRig(t, nil, withModel(g.model()))
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "p1"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "first call", func() bool { return g.count() == 1 })
	if status, sent := r.send(s.ID, contract.MessageFollowUp, "f1"); status != http.StatusAccepted || !sent.Queued {
		t.Fatalf("follow-up = %d %+v", status, sent)
	}
	g.open(0)
	testkit.Eventually(t, "follow-on call", func() bool { return g.count() == 2 })
	var body errorBody
	if code := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, s.ID), nil, &body); code != http.StatusConflict || body.Code != string(models.CodeBusy) {
		t.Fatalf("delete during follow-on Run = %d %+v, want 409 busy", code, body)
	}
	g.open(1)
	testkit.Eventually(t, "follow-on settled", func() bool { return !r.h.isRunning(s.ID) && !r.h.isAdmitted(s.ID) })
}

func deleteCanceledWhileWaiting(t *testing.T) {
	t.Helper()
	r, id, release := endingRig(t, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	status := r.serveDelete(ctx, id)
	// The pause lets the delete reach its wait; one canceled sooner is answered the same.
	time.AfterFunc(20*time.Millisecond, cancel)
	answersCanceled(t, status)
	// One that comes canceled cannot read the Record to know that the Run ended.
	answersCanceled(t, r.serveDelete(ctx, id))
	release()
	testkit.Eventually(t, "admission released", func() bool { return !r.h.isRunning(id) && !r.h.isAdmitted(id) })
	if code := r.do(http.MethodGet, path(contract.RouteSession, id), nil, nil); code != http.StatusOK {
		t.Fatalf("GET session after canceled delete = %d, want 200", code)
	}
}

func deleteCanceledWhileLocked(t *testing.T) {
	t.Helper()
	r := newRig(t, testkit.NewFakeModel(), nil)
	id := r.create(t.TempDir()).ID
	info, err := r.h.orch.sched.add(&schedule.Entry{
		ParentSession: id, Mode: contract.SpawnModeNotify, Kind: contract.ScheduleKindOnce, NextRunAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	stored := func() bool {
		_, ok := r.scheduled(info.ID)
		return ok
	}
	unlock := sync.OnceFunc(r.h.sessionLife.lock(id))
	t.Cleanup(unlock)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	status := r.serveDelete(ctx, id)
	testkit.Eventually(t, "the delete to wait for the lock", func() bool {
		r.h.sessionLife.mu.Lock()
		defer r.h.sessionLife.mu.Unlock()
		return r.h.sessionLife.locks[id].refs == 2
	})
	cancel()
	unlock()
	answersCanceled(t, status)
	if code := r.do(http.MethodGet, path(contract.RouteSession, id), nil, nil); code != http.StatusOK || !stored() {
		t.Fatalf("after a canceled delete the Session = %d and its schedule is stored = %t, want 200 and true", code, stored())
	}
	if code := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, id), nil, nil); code != http.StatusOK || stored() {
		t.Fatalf("delete = %d and the schedule is stored = %t, want 200 and false", code, stored())
	}
}

func deleteCanceledDuringAReservation(t *testing.T) {
	t.Helper()
	r := newRig(t, testkit.NewFakeModel(), nil)
	id := r.create(t.TempDir()).ID
	if err := r.h.reserve(id); err != nil {
		t.Fatal(err)
	}
	defer r.h.unreserve(id)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	answersCanceled(t, r.serveDelete(ctx, id))
}
