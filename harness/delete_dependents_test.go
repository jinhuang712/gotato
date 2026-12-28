package harness

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/schedule"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// hookedStore is a listedStore that a test hooks into while Instances use it: it
// asks onDelete before it deletes a Session, tells onCreated of each that was made,
// and calls onLook once, as the next list was read.
type hookedStore struct {
	*listedStore

	onDelete  atomic.Pointer[func(id string) error]
	onCreated atomic.Pointer[func(id string)]
	onLook    atomic.Pointer[func()]
}

func (s *hookedStore) List(ctx context.Context, q store.ListQuery) (store.ListPage, error) {
	page, err := s.listedStore.List(ctx, q)
	if told := s.onLook.Swap(nil); told != nil {
		(*told)()
	}
	return page, err
}

// looksWith has told called as the next list was read, once both Instances of the
// cluster are over with the look they start with.
func (s *hookedStore) looksWith(t *testing.T, c *deleteCluster, told func()) {
	t.Helper()
	for _, node := range []*clusterNode{c.writer, c.other} {
		testkit.Eventually(t, "the look at every Session", func() bool {
			_, complete := node.h.reports.unread("")
			return complete
		})
	}
	s.onLook.Store(&told)
}

func (s *hookedStore) Delete(ctx context.Context, id string) error {
	if asked := s.onDelete.Load(); asked != nil {
		if err := (*asked)(id); err != nil {
			return err
		}
	}
	return s.listedStore.Delete(ctx, id)
}

func (s *hookedStore) Create(ctx context.Context, id string, entries []record.Entry, h record.Header) error {
	err := s.listedStore.Create(ctx, id, entries, h)
	if told := s.onCreated.Load(); told != nil && err == nil {
		(*told)(id)
	}
	return err
}

// deletesWith has asked called before a Session is deleted.
func (s *hookedStore) deletesWith(asked func(id string) error) { s.onDelete.Store(&asked) }

// detaches makes a helper a conversation of its own from elsewhere.
func (s *listedStore) detaches(t *testing.T, id string) {
	t.Helper()
	writer, err := store.OpenWriter(t.Context(), s, id, "someone")
	if err != nil {
		t.Error(err)
		return
	}
	writer.Record().Set(contract.SessionSpawnMode, contract.SpawnModeDetach)
	if err := writer.Release(t.Context()); err != nil {
		t.Error(err)
	}
}

// newHookedCluster is a deleteCluster on a store that the test hooks into.
func newHookedCluster(t *testing.T, forwards bool) (*deleteCluster, *hookedStore) {
	t.Helper()
	records := &hookedStore{listedStore: newListedStore()}
	c := &deleteCluster{liveness: &downLiveness{liveness: records.MemoryStore}}
	c.shared = store.Store{Records: records, Liveness: c.liveness}
	allow := func(address string) bool { return forwards && strings.HasPrefix(address, "http://127.0.0.1:") }
	c.writer = newClusterNode(t, c.shared, streamModel{says: make(chan models.ModelEvent)}, allow)
	c.other = newClusterNode(t, c.shared, streamModel{says: make(chan models.ModelEvent)}, allow)
	c.parent = c.writer.stores(t, map[string]string{contract.SessionMCPOff: "late"})
	return c, records
}

// deleteAnswer is the answer to a delete, once it is there.
func deleteAnswer(t *testing.T, answers <-chan deleted) deleted {
	t.Helper()
	return testkit.Receive(t, "the answer to the delete", answers)
}

// stays fails the test unless all that depends on the Session is there and at work
// as before. A detached schedule may know by now which servers are off for the
// Session, which nobody asks it while the Session is there.
func (d *dependents) stays(t *testing.T) {
	t.Helper()
	entry := d.before[d.outlives]
	entry.MCPOff = d.schedules(t)[d.outlives].MCPOff
	d.before[d.outlives] = entry
	d.untouched(t)
}

// A delete that is refused after it was looked at, or that fails, takes nothing
// from the Session: what goes with it goes once it is known to be gone.
func TestADeleteThatDoesNotHappenDestroysNothing(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		prepare func(*testing.T, *deleteCluster, *hookedStore, *http.Request)
		status  int
		gone    bool
		// unasked says that nothing at all was changed, the servers of the detached
		// schedule included.
		unasked bool
	}{
		"another Instance claims it after the look": {func(t *testing.T, c *deleteCluster, records *hookedStore, _ *http.Request) {
			t.Helper()
			records.looksWith(t, c, func() { c.claims(t) })
		}, http.StatusConflict, false, false},
		"the Instance drains": {func(t *testing.T, c *deleteCluster, _ *hookedStore, _ *http.Request) {
			t.Helper()
			go func() { _ = c.other.h.runner.Drain(context.Background()) }()
			testkit.Eventually(t, "the drain", c.other.h.runner.Draining)
		}, http.StatusServiceUnavailable, false, false},
		"the header names another Session": {func(_ *testing.T, _ *deleteCluster, _ *hookedStore, request *http.Request) {
			request.Header.Set(httpapi.SessionIDHeader, "another")
		}, http.StatusBadRequest, false, true},
		"the store fails": {func(_ *testing.T, _ *deleteCluster, records *hookedStore, _ *http.Request) {
			records.deletesWith(func(string) error { return errStoreDown })
		}, http.StatusServiceUnavailable, false, false},
		"the Session is not there": {func(t *testing.T, c *deleteCluster, _ *hookedStore, _ *http.Request) {
			t.Helper()
			if err := c.other.h.runner.DeleteSession(t.Context(), c.parent); err != nil {
				t.Fatal(err)
			}
		}, http.StatusNotFound, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, records := newHookedCluster(t, false)
			d := dependOn(t, c.other, c.parent)
			request := c.deletion(t)
			tc.prepare(t, c, records, request)
			if got := deleteAnswer(t, c.asks(request)); got.status != tc.status {
				t.Errorf("delete = %d %+v, want %d", got.status, got.body, tc.status)
			}
			if tc.unasked {
				d.untouched(t)
			}
			d.stays(t)
			if gone := d.seq(t, c.parent) == 0; gone != tc.gone {
				t.Errorf("the Session is gone = %t, want %t", gone, tc.gone)
			}
		})
	}
}

// While the schedules cannot be read, a Session with servers off is not deleted,
// since its detached schedules would have them on once it is gone. One with none off
// is, and its notify schedule starts nothing when the file is back.
func TestADeleteWhileTheSchedulesCannotBeRead(t *testing.T) {
	t.Parallel()
	for name, off := range map[string]string{"with a server off": "late", "with none off": ""} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			r := newRig(t, testkit.NewFakeModel(), func(c *testConfig) { c.DataDir = dir })
			parent := r.stores(map[string]string{contract.SessionMCPOff: off})
			helper := r.stores(map[string]string{contract.SessionParent: parent, contract.SessionSpawnMode: contract.SpawnModeNotify})
			planned, err := r.h.sched.add(&schedule.Entry{
				ParentSession: parent, Mode: contract.SpawnModeNotify, Kind: contract.ScheduleKindInterval, Expr: "10m",
				Model: haiku, NextRunAt: time.Now().Add(time.Hour),
			})
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, schedule.File)
			whole, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("damaged"), 0o600); err != nil {
				t.Fatal(err)
			}
			got := deleted{}
			got.status = r.do(http.MethodDelete, path(contract.RuntimeRouteSession, parent), nil, &got.body)
			if off != "" {
				wantUnknown(t, "the delete", got)
			} else if got.status != http.StatusOK {
				t.Errorf("delete = %d %+v, want 200", got.status, got.body)
			}
			for what, id := range map[string]string{"Session": parent, "helper": helper} {
				if _, err := r.h.runner.Record(t.Context(), id); isNotFound(err) != (off == "") {
					t.Errorf("the %s = %v, want it stored: %t", what, err, off != "")
				}
			}
			if off != "" {
				return
			}

			if err := os.WriteFile(file, whole, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := r.h.sched.book.Change(func(items schedule.Items) bool {
				items[planned.ID].NextRunAt = time.Now().Add(-time.Second)
				return true
			}); err != nil {
				t.Fatal(err)
			}
			r.h.sched.poke()
			testkit.Eventually(t, "the schedule of a Session that is gone to go", func() bool { _, there := r.scheduled(planned.ID); return !there })
			if calls := r.model.Calls(); calls != 0 {
				t.Errorf("the schedule of a Session that is gone called the model %d times", calls)
			}
		})
	}
}

// toldWriter closes told as the first of an answer reaches the Client.
type toldWriter struct {
	*httptest.ResponseRecorder

	once sync.Once
	told chan struct{}
}

func newToldWriter() *toldWriter {
	return &toldWriter{ResponseRecorder: httptest.NewRecorder(), told: make(chan struct{})}
}

func (w *toldWriter) WriteHeader(code int) {
	w.once.Do(func() { close(w.told) })
	w.ResponseRecorder.WriteHeader(code)
}

func (w *toldWriter) Write(b []byte) (int, error) {
	w.once.Do(func() { close(w.told) })
	return w.ResponseRecorder.Write(b)
}

// clinging is a Session with a helper that ignores its stop for now, one that is
// idle, and a notify schedule.
type clinging struct {
	*detachRig

	parent, stuck, idle, planned string
}

func newClinging(t *testing.T) *clinging {
	t.Helper()
	d := newDetachRig(t, nil)
	c := &clinging{detachRig: d, parent: d.create(t.TempDir()).ID}
	c.stuck = d.spawn(c.parent, contract.SpawnArgs{Prompt: "cling", Mode: contract.SpawnModeNotify})
	testkit.Receive(t, "the helper to work", d.clings)
	c.idle = d.spawn(c.parent, contract.SpawnArgs{Prompt: "one"})
	info, err := d.h.sched.add(&schedule.Entry{
		ParentSession: c.parent, Mode: contract.SpawnModeNotify, Kind: contract.ScheduleKindOnce, NextRunAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	c.planned = info.ID
	return c
}

func (c *clinging) isStored(id string) bool {
	c.t.Helper()
	_, err := c.h.runner.Record(c.t.Context(), id)
	if err != nil && !isNotFound(err) {
		c.t.Fatal(err)
	}
	return err == nil
}

// The Client hears that the Session is deleted once its helpers are too, and one
// that goes away meanwhile does not have them left behind.
func TestADeleteIsAnsweredOnceItsHelpersAreGone(t *testing.T) {
	t.Parallel()
	for name, leaves := range map[string]bool{"the Client waits": false, "the Client goes away": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newClinging(t)
			ctx, leave := context.WithCancel(t.Context())
			defer leave()
			answer, served := newToldWriter(), make(chan struct{})
			go func() {
				defer close(served)
				c.h.Handler().ServeHTTP(answer, httptest.NewRequestWithContext(ctx, http.MethodDelete, path(contract.RuntimeRouteSession, c.parent), http.NoBody))
			}()
			testkit.Receive(t, "the helper to be stopped", c.clings)
			if leaves {
				leave()
			}
			select {
			case <-answer.told:
				t.Error("the delete was answered while a helper still worked")
			case <-served:
				t.Error("the delete was over while a helper still worked")
			case <-time.After(10 * pollEvery):
			}
			c.release()
			testkit.Receive(t, "the delete", served)
			if answer.Code != http.StatusOK {
				t.Errorf("delete = %d, want 200", answer.Code)
			}
			for what, id := range map[string]string{"Session": c.parent, "helper at work": c.stuck, "idle helper": c.idle} {
				if c.isStored(id) {
					t.Errorf("the %s is still stored", what)
				}
			}
			if _, ok := c.scheduled(c.planned); ok {
				t.Error("the notify schedule is still there")
			}
		})
	}
}

// A helper that another Instance detached after the helpers were listed is a
// conversation of its own, and stays.
func TestADeleteLeavesAHelperThatWasDetachedMeanwhile(t *testing.T) {
	t.Parallel()
	c, records := newHookedCluster(t, false)
	d := dependOn(t, c.other, c.parent)
	records.looksWith(t, c, func() { records.detaches(t, d.idle) })
	if got := deleteAnswer(t, c.deletes(t)); got.status != http.StatusOK {
		t.Fatalf("delete = %d %+v, want 200", got.status, got.body)
	}
	if d.seq(t, d.idle) == 0 {
		t.Error("the Session that was detached meanwhile was deleted")
	}
	if d.seq(t, d.working) != 0 {
		t.Error("the helper at work is still stored")
	}
}

// A schedule that fired as the delete looked at the helpers made one more, which
// goes with the Session too.
func TestADeleteTakesTheHelperThatCameAfterItsLook(t *testing.T) {
	t.Parallel()
	c, records := newHookedCluster(t, false)
	late := ""
	records.looksWith(t, c, func() {
		late = c.other.stores(t, map[string]string{contract.SessionParent: c.parent, contract.SessionSpawnMode: contract.SpawnModeNotify})
	})
	if got := deleteAnswer(t, c.deletes(t)); got.status != http.StatusOK {
		t.Fatalf("delete = %d %+v, want 200", got.status, got.body)
	}
	if _, err := c.other.h.runner.Record(t.Context(), late); !isNotFound(err) {
		t.Errorf("the late helper is still stored: %v", err)
	}
}
