package harness

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/schedule"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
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
	// code is that of a refused delete, or empty for the one of its status.
	code models.ErrorCode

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
	if r.Method == http.MethodDelete && a.code != "" {
		body.Code = string(a.code)
	}
	WriteJSON(w, status, body)
}

// newAwayHelper is a cluster whose parent has a helper that away holds.
func newAwayHelper(t *testing.T, away *awayHelper) (c *deleteCluster, helper string) {
	t.Helper()
	peer := httptest.NewServer(away)
	t.Cleanup(peer.Close)
	c, _ = newHookedCluster(t, true)
	helper = c.other.stores(t, map[string]string{contract.SessionParent: c.parent, contract.SessionSpawnMode: contract.SpawnModeNotify})
	if err := c.shared.Liveness.Beat(t.Context(), store.InstanceRow{ID: "remote-peer", Address: peer.URL}, time.Minute); err != nil {
		t.Fatal(err)
	}
	var err error
	if away.writer, err = store.OpenWriter(t.Context(), c.shared.Records, helper, "remote-peer"); err != nil {
		t.Fatal(err)
	}
	return c, helper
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
			c, helper := newAwayHelper(t, away)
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

// holdHelper claims the helper as a live writer outside the cluster.
// No Daemon in the fixture may settle this claim while the test holds it.
func (c *deleteCluster) holdHelper(t *testing.T, id string) *store.Writer {
	t.Helper()
	const instance = "holding-peer"
	if err := c.shared.Liveness.Beat(t.Context(), store.InstanceRow{ID: instance}, time.Minute); err != nil {
		t.Fatal(err)
	}
	writer, err := store.OpenWriter(t.Context(), c.shared.Records, id, instance)
	if err != nil {
		t.Fatal(err)
	}
	return writer
}

// A helper can be released and detached after the parent was listed but
// before the deleting Daemon finds the new writer.
func TestCleanupSkipsAHelperDetachedDuringLookup(t *testing.T) {
	t.Parallel()
	c, _ := newHookedCluster(t, true)
	id := c.writer.stores(t, map[string]string{contract.SessionParent: c.parent, contract.SessionSpawnMode: contract.SpawnModeNotify})
	planned, err := c.other.h.sched.add(&schedule.Entry{
		Kind: contract.ScheduleKindOnce, Prompt: "later", Mode: contract.SpawnModeNotify, ParentSession: id, NextRunAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	// The writer commits a detach while the first delete looks it up.
	writer := c.holdHelper(t, id)
	// Ignore background liveness checks from either Daemon.
	type cleanupKey struct{}
	ctx := context.WithValue(t.Context(), cleanupKey{}, true)
	detach := func(lookup context.Context) {
		if lookup.Value(cleanupKey{}) == nil {
			return
		}
		c.liveness.asked.Store(nil)
		writer.Record().Set(contract.SessionSpawnMode, contract.SpawnModeDetach)
		if err := writer.Release(t.Context()); err != nil {
			t.Error(err)
		}
	}
	c.liveness.asked.Store(&detach)
	if err := c.other.h.deleteHelper(ctx, nil, c.parent, id); err != nil {
		t.Fatal(err)
	}
	if still, err := c.writer.h.isStillHelperOf(t.Context(), c.parent, id); err != nil || still {
		t.Fatalf("want an independent Session, got helper=%v, err=%v", still, err)
	}
	items, err := c.other.h.sched.book.Read()
	if err != nil || items[planned.ID] == nil {
		t.Fatalf("missing schedule of the detached Session: %v", err)
	}
}

// An Instance may refuse to delete the helper it stopped since it has it no more, or
// is at work on it once again. The helper goes all the same.
func TestAHelperThatIsHeldForAMomentElsewhereGoes(t *testing.T) {
	t.Parallel()
	for _, code := range []models.ErrorCode{host.CodeNotWriter, models.CodeBusy} {
		t.Run("the other Instance answers "+string(code), func(t *testing.T) {
			t.Parallel()
			c, helper := newAwayHelper(t, &awayHelper{stop: http.StatusAccepted, remove: http.StatusConflict, notRun: true, code: code})
			c.deletesWithHelper(t, helper)
		})
	}
	// One that nothing may be sent to holds it for one write, such as the mark of a report.
	t.Run("out of reach", func(t *testing.T) {
		t.Parallel()
		c, records := newHookedCluster(t, false)
		helper := c.other.stores(t, map[string]string{contract.SessionParent: c.parent, contract.SessionSpawnMode: contract.SpawnModeNotify})
		ask, deleting, goOn := holdOnce(c.parent)
		t.Cleanup(goOn)
		records.deletesWith(ask)
		answer := c.deletes(t)
		testkit.Receive(t, "the delete of the parent", deleting)
		writer := c.holdHelper(t, helper)
		// The Runner asks who holds the helper, and the Harness where that one is.
		var asks atomic.Int32
		told := func(context.Context) {
			if asks.Add(1) == 2 {
				_ = writer.Release(context.Background())
			}
		}
		c.liveness.asked.Store(&told)
		goOn()
		c.goneWithHelper(t, deleteAnswer(t, answer), helper)
	})
}

// A helper that another Instance keeps hold of takes no time of the others: they are
// gone before it is let go, and it goes then.
func TestAHelperThatIsHeldElsewhereKeepsNoOther(t *testing.T) {
	t.Parallel()
	c, records := newHookedCluster(t, false)
	helpers := make([]string, 4)
	for i := range helpers {
		helpers[i] = c.other.stores(t, map[string]string{contract.SessionParent: c.parent, contract.SessionSpawnMode: contract.SpawnModeNotify})
	}
	// They are deleted in this order.
	slices.Sort(helpers)
	ask, deleting, goOn := holdOnce(c.parent)
	t.Cleanup(goOn)
	records.deletesWith(ask)
	answer := c.deletes(t)
	testkit.Receive(t, "the delete of the parent", deleting)
	writer := c.holdHelper(t, helpers[0])
	goOn()
	testkit.Eventually(t, "the other helpers to go", func() bool {
		return !slices.ContainsFunc(helpers[1:], func(id string) bool {
			_, err := c.other.h.runner.Record(t.Context(), id)
			return !isNotFound(err)
		})
	})
	select {
	case got := <-answer:
		t.Errorf("the delete was answered with %d while a helper was left", got.status)
	default:
	}
	if err := writer.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.goneWithHelper(t, deleteAnswer(t, answer), helpers[0])
}

// deletesWithHelper deletes the parent, and fails the test unless the helper goes.
func (c *deleteCluster) deletesWithHelper(t *testing.T, helper string) {
	t.Helper()
	c.goneWithHelper(t, deleteAnswer(t, c.deletes(t)), helper)
}

func (c *deleteCluster) goneWithHelper(t *testing.T, got deleted, helper string) {
	t.Helper()
	if got.status != http.StatusOK {
		t.Fatalf("delete = %d %+v, want 200", got.status, got.body)
	}
	for what, id := range map[string]string{"parent": c.parent, "helper": helper} {
		if _, err := c.other.h.runner.Record(t.Context(), id); !isNotFound(err) {
			t.Errorf("the %s is still stored: %v", what, err)
		}
	}
}

// newHookedDesk is two Daemons on one data directory that know each other, the older
// first, on a store that the test hooks into.
func newHookedDesk(t *testing.T) (older, younger *detachRig, records *hookedStore) {
	t.Helper()
	// A socket's path has a limit that t.TempDir passes.
	run, err := os.MkdirTemp("/tmp", "gd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(run) })
	records = &hookedStore{listedStore: newListedStore()}
	dir := t.TempDir()
	daemon := func(own, other string) *detachRig {
		d := newDetachRig(t, func(c *testConfig) {
			records.use(c)
			c.DataDir, c.Store.Records = dir, records
			c.Peers = func() []string { return []string{filepath.Join(run, other)} }
		})
		serveOn(t, filepath.Join(run, own), d.h.Handler())
		return d
	}
	return daemon("a", "b"), daemon("b", "a"), records
}

// A schedule may fire in one Daemon as another deletes the Session it reports to,
// after that one last looked at who runs what. Its helper goes with the Session, and
// so does the schedule. What is independent goes on.
func TestADeleteReachesAHelperThatStartsMeanwhileInAnotherDaemon(t *testing.T) {
	t.Parallel()
	older, younger, records := newHookedDesk(t)
	parent := older.create(t.TempDir()).ID
	ask, deleting, goOn := holdOnce(parent)
	t.Cleanup(goOn)
	records.deletesWith(ask)
	answer := make(chan int, 1)
	go func() { answer <- older.do(http.MethodDelete, path(contract.RuntimeRouteSession, parent), nil, nil) }()
	testkit.Receive(t, "the delete of the parent", deleting)

	planned := map[string]string{}
	for _, mode := range []string{contract.SpawnModeNotify, contract.SpawnModeDetach} {
		info, err := younger.h.sched.add(&schedule.Entry{
			Kind: contract.ScheduleKindInterval, Expr: "10m", Prompt: "work\nhold", Mode: mode, ParentSession: parent, Model: haiku,
			NextRunAt: time.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		planned[mode] = info.ID
	}
	started := map[string]string{}
	testkit.Eventually(t, "both schedules to run", func() bool {
		for _, id := range younger.h.sessions.admittedIDs() {
			if younger.h.sessions.runOf(id) != "" {
				started[younger.metadata(id)[contract.SessionSpawnMode]] = id
			}
		}
		return len(started) == 2
	})
	goOn()
	if status := testkit.Receive(t, "the answer to the delete", answer); status != http.StatusOK {
		t.Fatalf("delete = %d, want 200", status)
	}

	helper, own := started[contract.SpawnModeNotify], started[contract.SpawnModeDetach]
	if _, err := older.h.runner.Record(t.Context(), helper); !isNotFound(err) {
		t.Errorf("the helper is still stored: %v", err)
	}
	if younger.h.isAdmitted(helper) {
		t.Error("the helper still works in the other Daemon")
	}
	if !younger.h.isRunning(own) {
		t.Error("the independent Session was stopped")
	}
	if _, there := younger.scheduled(planned[contract.SpawnModeNotify]); there {
		t.Error("the schedule that reports to the deleted Session is still there")
	}
	if _, there := younger.scheduled(planned[contract.SpawnModeDetach]); !there {
		t.Error("the independent schedule is gone")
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
