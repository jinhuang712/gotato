package harness

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/schedule"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/store"
)

// A Session whose helper works in an Instance that nothing may be sent to is not
// deleted, nor one whose helper's writer is not known: all goes on as before.
func TestADeleteIsRefusedWhileAHelperIsOutOfReach(t *testing.T) {
	t.Parallel()
	t.Run("it may not forward", func(t *testing.T) {
		t.Parallel()
		c, _ := newHookedCluster(t, false)
		d := dependOn(t, c.writer, c.parent)
		request := c.deletion(t)
		request.Header.Set("Authorization", "Bearer secret")
		c.notWriter(t, deleteAnswer(t, c.asks(request)))
		d.untouched(t)
		if d.seq(t, c.parent) == 0 {
			t.Error("the Session was deleted")
		}
		c.writer.mu.Lock()
		defer c.writer.mu.Unlock()
		if len(c.writer.auths) != 0 {
			t.Errorf("an address that is not allowed was sent the credentials %q", c.writer.auths)
		}
	})
	t.Run("it cannot tell who has the helper", func(t *testing.T) {
		t.Parallel()
		c, _ := newHookedCluster(t, true)
		d := dependOn(t, c.writer, c.parent)
		down := errors.New("the liveness table is down")
		c.liveness.down.Store(&down)
		got := deleteAnswer(t, c.deletes(t))
		c.liveness.down.Store(nil)
		wantUnknown(t, "the delete", got)
		d.untouched(t)
		if d.seq(t, c.parent) == 0 {
			t.Error("the Session was deleted")
		}
	})
}

// A helper at work in an Instance that may be sent to is stopped and deleted
// there. The notify schedule that this Instance keeps for itself starts nothing
// for a Session that is gone, and goes. What was detached goes on.
func TestADeleteReachesTheHelpersOfAnotherInstance(t *testing.T) {
	t.Parallel()
	c, _ := newHookedCluster(t, true)
	d := dependOn(t, c.writer, c.parent)
	request := c.deletion(t)
	request.Header.Set("Authorization", "Bearer secret")
	request.Header.Set(httpapi.SessionIDHeader, " "+c.parent+" ")
	if got := deleteAnswer(t, c.asks(request)); got.status != http.StatusOK {
		t.Fatalf("delete = %d %+v, want 200", got.status, got.body)
	}
	for what, id := range map[string]string{"parent": c.parent, "helper at work": d.working, "idle helper": d.idle} {
		if d.seq(t, id) != 0 {
			t.Errorf("the %s is still stored", what)
		}
	}
	if c.writer.h.isAdmitted(d.working) {
		t.Error("the helper still works in the other Instance")
	}
	if d.seq(t, d.detached) == 0 {
		t.Error("the detached Session was deleted")
	}
	c.writer.mu.Lock()
	auths := slices.Compact(slices.Clone(c.writer.auths))
	c.writer.mu.Unlock()
	if !slices.Equal(auths, []string{"Bearer secret"}) {
		t.Errorf("the allowed Instance was sent %q, want the Client's own credentials", auths)
	}

	before := c.writer.h.runner.ActiveRuns()
	d.comeDue(t)
	testkit.Eventually(t, "the detached schedule to run", func() bool {
		return d.schedules(t)[d.outlives].RunCount == 1 && c.writer.h.runner.ActiveRuns() > before
	})
	testkit.Eventually(t, "the schedule of a Session that is gone to go", func() bool { _, there := d.schedules(t)[d.notifies]; return !there })
	if got := c.writer.h.runner.ActiveRuns() - before; got != 1 {
		t.Errorf("%d Runs came of the schedules, want that of the detached one", got)
	}
	d.madeNothingFor(t, c.parent)
}

// comeDue has both schedules come due now, again and again, on a model that is there.
func (d *dependents) comeDue(t *testing.T) {
	t.Helper()
	err := d.node.h.sched.book.Change(func(items schedule.Items) bool {
		for _, item := range items {
			item.Kind, item.Expr, item.NextRunAt, item.Model = contract.ScheduleKindInterval, "10m", time.Now().Add(-time.Second), "db/model-1"
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	d.node.h.sched.poke()
}

// madeNothingFor fails the test if a background helper of the Session parent is
// stored.
func (d *dependents) madeNothingFor(t *testing.T, parent string) {
	t.Helper()
	helpers, err := d.node.h.helpersOf(t.Context(), parent)
	if err != nil {
		t.Fatal(err)
	}
	if len(helpers) != 0 {
		t.Errorf("the helpers %q are stored of a Session that is gone", helpers)
	}
}

// A Session that goes between the look of a firing at it and the start of the Run
// is reported to by nobody: the Session made for the firing goes again.
func TestAFiringWhoseSessionGoesMeanwhileStartsNothing(t *testing.T) {
	t.Parallel()
	c, records := newHookedCluster(t, false)
	d := dependOn(t, c.writer, c.parent)
	made := make(chan string, 1)
	created := func(id string) {
		if doc, err := c.other.h.runner.Record(t.Context(), id); err == nil && doc.Metadata[contract.SessionSpawnMode] == contract.SpawnModeNotify {
			if err := records.MemoryStore.Delete(t.Context(), c.parent); err == nil {
				made <- id
			}
		}
	}
	records.onCreated.Store(&created)
	runs := c.writer.h.runner.ActiveRuns()
	if err := c.writer.h.sched.cancel(d.outlives); err != nil {
		t.Fatal(err)
	}
	d.comeDue(t)
	child := testkit.Receive(t, "the Session of the firing", made)
	testkit.Eventually(t, "the schedule to go", func() bool { return len(d.schedules(t)) == 0 })
	if d.seq(t, child) != 0 {
		t.Error("the Session made for a parent that is gone is still stored")
	}
	if got := c.writer.h.runner.ActiveRuns(); got != runs {
		t.Errorf("%d Runs go, want the %d of before", got, runs)
	}
}

// awayHelper is another Instance that holds a helper, which a test speaks for. It
// answers a stop and a delete with a status each, and lets the helper go a while
// after it was asked to stop it.
type awayHelper struct {
	stop, remove int
	notRun       bool
	stray        string
	writer       *store.Writer

	released, early atomic.Bool
	stops, deletes  atomic.Int32
}

func (a *awayHelper) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	status := a.remove
	if r.Method == http.MethodDelete {
		a.deletes.Add(1)
		if !a.released.Load() {
			a.early.Store(true)
		}
	} else {
		status = a.stop
		a.stops.Add(1)
		time.AfterFunc(3*helperEndPoll, func() {
			a.released.Store(true)
			_ = a.writer.Release(context.Background())
		})
	}
	w.Header().Set("Location", a.stray)
	body := errorBody{Message: "no", NotRun: a.notRun}
	switch status {
	case http.StatusConflict:
		body.Code = string(models.CodeInvalidState)
	case http.StatusServiceUnavailable:
		body.Code = string(models.CodeStoreFailure)
	}
	WriteJSON(w, status, body)
}

// An Instance that has a helper is asked once to stop it, and once to delete it as
// it let the helper go. One that does not stop it is not asked to delete it, and no
// request follows a redirect. What it keeps stays.
func TestAHelperThatAnotherInstanceKeepsIsAskedForOnce(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		stop, remove int
		notRun       bool
		deletes      int32
	}{
		"it refuses the delete":      {stop: http.StatusAccepted, remove: http.StatusConflict, deletes: 1},
		"it redirects the delete":    {stop: http.StatusAccepted, remove: http.StatusTemporaryRedirect, deletes: 1},
		"it has no Run to stop":      {stop: http.StatusConflict, remove: http.StatusConflict, deletes: 1},
		"it cannot store the stop":   {stop: http.StatusServiceUnavailable, remove: http.StatusConflict, deletes: 1},
		"its store refuses the stop": {stop: http.StatusServiceUnavailable, notRun: true, remove: http.StatusOK},
		"it does not let it be":      {stop: http.StatusForbidden, remove: http.StatusOK},
		"it fails to stop it":        {stop: http.StatusInternalServerError, remove: http.StatusOK},
		"it redirects the stop":      {stop: http.StatusTemporaryRedirect, remove: http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var strayed atomic.Int32
			stray := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { strayed.Add(1) }))
			t.Cleanup(stray.Close)
			away := &awayHelper{stop: tc.stop, remove: tc.remove, notRun: tc.notRun, stray: stray.URL}
			peer := httptest.NewServer(away)
			t.Cleanup(peer.Close)
			c, _ := newHookedCluster(t, true)
			helper := c.other.stores(t, map[string]string{contract.SessionParent: c.parent, contract.SessionSpawnMode: contract.SpawnModeNotify})
			if err := c.shared.Liveness.Beat(t.Context(), store.InstanceRow{ID: "remote-peer", Address: peer.URL}, time.Minute); err != nil {
				t.Fatal(err)
			}
			var err error
			if away.writer, err = store.OpenWriter(t.Context(), c.shared.Records, helper, "remote-peer"); err != nil {
				t.Fatal(err)
			}
			if got := deleteAnswer(t, c.deletes(t)); got.status != http.StatusOK {
				t.Fatalf("delete = %d %+v, want 200", got.status, got.body)
			}
			if stops, deletes := away.stops.Load(), away.deletes.Load(); stops != 1 || deletes != tc.deletes {
				t.Errorf("the other Instance was asked %d times to stop the helper and %d times to delete it, want once and %d times", stops, deletes, tc.deletes)
			}
			if away.early.Load() {
				t.Error("the other Instance was asked to delete the helper while it still had it at work")
			}
			if got := strayed.Load(); got != 0 {
				t.Errorf("%d requests followed the redirect", got)
			}
			if _, err := c.other.h.runner.Record(t.Context(), helper); err != nil {
				t.Errorf("the helper that is held elsewhere: %v, want it stored", err)
			}
		})
	}
}

// On a desk the other Daemon ends the helper it runs, and the Session it reports
// to is deleted here.
func TestADeleteReachesTheHelperOfAnotherDaemon(t *testing.T) {
	t.Parallel()
	a, b := newDetachDesk(t)
	parent := a.create(t.TempDir()).ID
	child := a.spawn(parent, contract.SpawnArgs{Prompt: "work\nhold", Mode: contract.SpawnModeNotify})
	own := a.spawn(parent, contract.SpawnArgs{Prompt: "more\nhold", Mode: contract.SpawnModeDetach})
	b.remove(parent)
	if _, err := b.h.runner.Record(t.Context(), child); !isNotFound(err) {
		t.Errorf("the helper is still stored: %v", err)
	}
	if a.h.isAdmitted(child) {
		t.Error("the helper still works in the other Daemon")
	}
	if !a.h.isRunning(own) {
		t.Error("the detached Session was stopped")
	}
}
