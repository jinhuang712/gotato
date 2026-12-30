package harness

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/schedule"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/store"
)

// downLiveness is a Liveness that fails with down, once that is set, when it is
// asked about an Instance.
type downLiveness struct {
	splitLiveness

	down atomic.Pointer[error]
	// asked is told of each answer about an Instance before it is given.
	asked atomic.Pointer[func(context.Context)]
}

func (l *downLiveness) Instance(ctx context.Context, id string) (store.InstanceState, error) {
	if down := l.down.Load(); down != nil {
		return store.InstanceState{}, *down
	}
	state, err := l.splitLiveness.Instance(ctx, id)
	if told := l.asked.Load(); told != nil {
		(*told)(ctx)
	}
	return state, err
}

// deleteCluster is two Instances on one Store that share no socket. A Client asks
// other to delete the idle Session parent, which writer comes to hold.
type deleteCluster struct {
	writer, other *clusterNode
	shared        store.Store
	liveness      *downLiveness
	parent        string
}

func newDeleteCluster(t *testing.T, forwards bool) *deleteCluster {
	t.Helper()
	mem := store.NewMemoryStore()
	c := &deleteCluster{liveness: &downLiveness{liveness: mem}}
	c.shared = store.Store{Records: splitRecords{records: mem, lister: mem}, Liveness: c.liveness}
	allow := func(address string) bool { return forwards && strings.HasPrefix(address, "http://127.0.0.1:") }
	// Neither model ever answers, so a Run goes on until it is stopped.
	c.writer = newClusterNode(t, c.shared, streamModel{says: make(chan models.ModelEvent)}, allow)
	c.other = newClusterNode(t, c.shared, streamModel{says: make(chan models.ModelEvent)}, allow)
	c.parent = c.writer.stores(t, map[string]string{contract.SessionMCPOff: "late"})
	return c
}

// stores creates a Session with metadata in the node, and returns its ID.
func (n *clusterNode) stores(t *testing.T, metadata map[string]string) string {
	t.Helper()
	info, err := n.h.runner.CreateSession(t.Context(), host.CreateSessionRequest{Metadata: metadata})
	if err != nil {
		t.Fatal(err)
	}
	return info.ID
}

// runs starts a Run of the Session in the node, which goes on.
func (n *clusterNode) runs(t *testing.T, id string) {
	t.Helper()
	if _, err := n.h.startRun(t.Context(), id, byPerson(contract.Prompt{Text: "work"}), nil); err != nil {
		t.Fatal(err)
	}
	testkit.Eventually(t, "the Run to go", func() bool { return n.h.isRunning(id) })
}

// claims has writer hold the parent with no Run of it going there.
func (c *deleteCluster) claims(t *testing.T) {
	t.Helper()
	c.claimsAs(t, c.writer.h.runner.Instance())
}

// claimsAs has the named Instance hold the parent.
func (c *deleteCluster) claimsAs(t *testing.T, instance string) {
	t.Helper()
	if _, err := store.OpenWriter(t.Context(), c.shared.Records, c.parent, instance); err != nil {
		t.Fatal(err)
	}
}

// deleted is the answer to a delete.
type deleted struct {
	status int
	header http.Header
	body   errorBody
}

// deletion is a Client's request to delete the parent.
func (c *deleteCluster) deletion(t *testing.T) *http.Request {
	t.Helper()
	return httptest.NewRequestWithContext(t.Context(), http.MethodDelete, path(contract.RuntimeRouteSession, c.parent), nil)
}

// deletes has a Client ask other to delete the parent, and sends the answer.
func (c *deleteCluster) deletes(t *testing.T) <-chan deleted {
	t.Helper()
	return c.asks(c.deletion(t))
}

// asks sends other the request, and sends its answer.
func (c *deleteCluster) asks(request *http.Request) <-chan deleted {
	answers := make(chan deleted, 1)
	go func() {
		answer := httptest.NewRecorder()
		c.other.h.Handler().ServeHTTP(answer, request)
		got := deleted{status: answer.Code, header: answer.Header()}
		_ = json.Unmarshal(answer.Body.Bytes(), &got.body)
		answers <- got
	}()
	return answers
}

// notWriter fails the test unless the delete was refused with the writer's address.
func (c *deleteCluster) notWriter(t *testing.T, got deleted) {
	t.Helper()
	address := c.writer.server.URL
	if got.status != http.StatusConflict || got.body.Code != string(host.CodeNotWriter) || got.body.Writer != address || !got.body.NotRun {
		t.Errorf("delete = %d %+v, want 409 not_writer, not run, with writer %s", got.status, got.body, address)
	}
	if header := got.header.Get(httpapi.WriterHeader); header != address {
		t.Errorf("%s = %q, want %q", httpapi.WriterHeader, header, address)
	}
}

// dependents is what depends on a Session in one Instance: a helper at work, one
// that is idle, a notify schedule, and a detached schedule made while the MCP
// server "fix" was off. The Session detached was spawned by it and depends on
// nothing.
type dependents struct {
	node                    *clusterNode
	working, idle, detached string
	notifies, outlives      string
	before                  map[string]schedule.Entry
	idleSeq                 uint64
}

func dependOn(t *testing.T, node *clusterNode, parent string) *dependents {
	t.Helper()
	spawned := func(mode string) string {
		return node.stores(t, map[string]string{contract.SessionParent: parent, contract.SessionSpawnMode: mode})
	}
	planned := func(mode string) string {
		info, err := node.h.sched.add(&schedule.Entry{
			Kind: contract.ScheduleKindOnce, Prompt: "later", Mode: mode, ParentSession: parent, NextRunAt: time.Now().Add(time.Hour),
			MCPOff: []string{"fix"},
		})
		if err != nil {
			t.Fatal(err)
		}
		return info.ID
	}
	d := &dependents{
		node:    node,
		working: spawned(contract.SpawnModeWait), idle: spawned(contract.SpawnModeNotify), detached: spawned(contract.SpawnModeDetach),
		notifies: planned(contract.SpawnModeNotify), outlives: planned(contract.SpawnModeDetach),
	}
	node.runs(t, d.working)
	d.before, d.idleSeq = d.schedules(t), d.seq(t, d.idle)
	return d
}

func (d *dependents) schedules(t *testing.T) map[string]schedule.Entry {
	t.Helper()
	items, err := d.node.h.sched.book.Read()
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string]schedule.Entry{}
	for id, item := range items {
		entries[id] = *item
	}
	return entries
}

// seq is the position of the last Entry of a stored Session, or 0 when it is gone.
func (d *dependents) seq(t *testing.T, id string) uint64 {
	t.Helper()
	doc, err := d.node.h.runner.Record(t.Context(), id)
	if err != nil && !isNotFound(err) {
		t.Fatal(err)
	}
	return doc.Seq
}

// untouched fails the test unless all is as it was before the delete.
func (d *dependents) untouched(t *testing.T) {
	t.Helper()
	if got := d.schedules(t); !reflect.DeepEqual(got, d.before) {
		t.Errorf("schedules = %+v, want %+v", got, d.before)
	}
	if !d.node.h.isRunning(d.working) || d.seq(t, d.working) == 0 {
		t.Error("the helper at work was stopped or deleted")
	}
	if got := d.seq(t, d.idle); got != d.idleSeq {
		t.Errorf("the idle helper is stored up to %d, want %d", got, d.idleSeq)
	}
	if d.seq(t, d.detached) == 0 {
		t.Error("the detached Session was deleted")
	}
}

// deletedWith fails the test unless the parent and what depends on it are gone, and
// the rest is there with the MCP servers that were off for the parent at the end.
func (d *dependents) deletedWith(t *testing.T, parent string) {
	t.Helper()
	for what, id := range map[string]string{"parent": parent, "helper at work": d.working, "idle helper": d.idle} {
		if d.seq(t, id) != 0 {
			t.Errorf("the %s is still stored", what)
		}
	}
	if d.seq(t, d.detached) == 0 {
		t.Error("the detached Session was deleted")
	}
	left := d.schedules(t)
	if _, ok := left[d.notifies]; ok {
		t.Error("the notify schedule is still there")
	}
	if entry, ok := left[d.outlives]; !ok || !slices.Equal(entry.MCPOff, []string{"late"}) {
		t.Errorf("the detached schedule is there: %v, with %q off, want late", ok, entry.MCPOff)
	}
}

// cannotTell is a delete that is refused since the store answers who is alive
// with cause.
func cannotTell(cause error) func(*testing.T, *deleteCluster) {
	return func(t *testing.T, c *deleteCluster) {
		t.Helper()
		c.claims(t)
		c.liveness.down.Store(&cause)
		defer c.liveness.down.Store(nil)
		got := <-c.deletes(t)
		if got.status != http.StatusServiceUnavailable || got.body.Code != string(models.CodeStoreFailure) || !got.body.NotRun || !got.body.Retryable {
			t.Errorf("delete = %d %+v, want 503 store_failure, not run and retryable", got.status, got.body)
		}
		for _, name := range []string{httpapi.NotRunHeader, httpapi.RetryableHeader} {
			if header := got.header.Get(name); header != "true" {
				t.Errorf("%s = %q, want true", name, header)
			}
		}
		if models.NotRun(cause) {
			t.Error("the error of the store itself was changed")
		}
	}
}

// An Instance that cannot delete a Session, because another one writes it or may
// do so, takes nothing from it: its schedules and helpers go on.
func TestARefusedDeleteLeavesWhatDependsOnTheSession(t *testing.T) {
	t.Parallel()
	for name, refused := range map[string]func(*testing.T, *deleteCluster){
		"it may not forward": func(t *testing.T, c *deleteCluster) {
			t.Helper()
			c.writer.runs(t, c.parent)
			c.notWriter(t, <-c.deletes(t))
			if !c.writer.h.isRunning(c.parent) {
				t.Error("the Run of the writer was stopped")
			}
		},
		"the delete was forwarded to it": func(t *testing.T, c *deleteCluster) {
			t.Helper()
			c.writer.runs(t, c.parent)
			request := c.deletion(t)
			request.Header.Set(httpapi.ForwardedHeader, "true")
			c.notWriter(t, <-c.asks(request))
		},
		"it is refused before it waits its turn": func(t *testing.T, c *deleteCluster) {
			t.Helper()
			c.claims(t)
			unlock := sync.OnceFunc(c.other.h.sessionLife.Lock(c.parent))
			defer unlock()
			got := testkit.Receive(t, "the delete to answer without the Session's lock, as another Instance writes it", c.deletes(t))
			c.notWriter(t, got)
		},
		"the writer claims it while the delete waits": func(t *testing.T, c *deleteCluster) {
			t.Helper()
			unlock := sync.OnceFunc(c.other.h.sessionLife.Lock(c.parent))
			defer unlock()
			answers := c.deletes(t)
			testkit.Eventually(t, "the delete to wait its turn", func() bool { return c.other.h.sessionLife.Users(c.parent) == 2 })
			c.claims(t)
			unlock()
			c.notWriter(t, <-answers)
		},
		"it cannot tell who writes it":             cannotTell(errors.New("the liveness table is down")),
		"the store says that it cannot tell of it": cannotTell(models.ErrorOf(models.CodeStoreFailure, "the liveness table is down")),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newDeleteCluster(t, false)
			d := dependOn(t, c.other, c.parent)
			refused(t, c)
			d.untouched(t)
			if d.seq(t, c.parent) == 0 {
				t.Error("the Session was deleted")
			}
		})
	}
}

// One that may forward has the writer delete the Session, with what depends on it
// there, or refuse to while its Run goes on. Any Instance deletes one whose writer
// is dead.
func TestAForwardedDeleteIsTheWritersToMake(t *testing.T) {
	t.Parallel()
	t.Run("the writer deletes it", func(t *testing.T) {
		t.Parallel()
		c := newDeleteCluster(t, true)
		d := dependOn(t, c.writer, c.parent)
		c.claims(t)
		if got := <-c.deletes(t); got.status != http.StatusOK {
			t.Fatalf("delete = %d %+v, want 200", got.status, got.body)
		}
		d.deletedWith(t, c.parent)
	})
	t.Run("what is left where it was asked for goes too", func(t *testing.T) {
		t.Parallel()
		c := newDeleteCluster(t, true)
		h := c.other.h
		var forgotten []models.SessionID
		h.cfg.Forget = func(id models.SessionID) { forgotten = append(forgotten, id) }
		if _, err := h.facts(t.Context(), c.parent); err != nil {
			t.Fatal(err)
		}
		h.reports.hand(h.reports.take("helper", c.parent), core.RunStatusCompleted, "done")
		c.claims(t)
		if got := <-c.deletes(t); got.status != http.StatusOK {
			t.Fatalf("delete = %d %+v, want 200", got.status, got.body)
		}
		if want := []models.SessionID{models.SessionID(c.parent)}; !slices.Equal(forgotten, want) {
			t.Errorf("Forget was called for %q, want %q", forgotten, want)
		}
		if got := h.reports.pending(c.parent); got != 0 {
			t.Errorf("%d reports are still on their way to it", got)
		}
		if _, held := h.sessions.factsOf(c.parent); held {
			t.Error("its facts are still kept")
		}
	})
	t.Run("so do the schedules that report to it there", func(t *testing.T) {
		t.Parallel()
		c := newDeleteCluster(t, true)
		planned := map[string]string{}
		for _, mode := range []string{contract.SpawnModeNotify, contract.SpawnModeDetach} {
			info, err := c.other.h.sched.add(&schedule.Entry{
				Kind: contract.ScheduleKindOnce, Prompt: "later", Mode: mode, ParentSession: c.parent, NextRunAt: time.Now().Add(time.Hour),
			})
			if err != nil {
				t.Fatal(err)
			}
			planned[mode] = info.ID
		}
		c.claims(t)
		if got := <-c.deletes(t); got.status != http.StatusOK {
			t.Fatalf("delete = %d %+v, want 200", got.status, got.body)
		}
		left, err := c.other.h.sched.list()
		if err != nil {
			t.Fatal(err)
		}
		if len(left) != 1 || left[0].ID != planned[contract.SpawnModeDetach] {
			t.Errorf("the schedules left are %+v, want the detached one alone", left)
		}
	})
	t.Run("the writer is dead", func(t *testing.T) {
		t.Parallel()
		c := newDeleteCluster(t, false)
		d := dependOn(t, c.other, c.parent)
		c.claimsAs(t, "crashed-instance")
		if got := <-c.deletes(t); got.status != http.StatusOK {
			t.Fatalf("delete = %d %+v, want 200", got.status, got.body)
		}
		d.deletedWith(t, c.parent)
	})
	t.Run("the writer is at work", func(t *testing.T) {
		t.Parallel()
		c := newDeleteCluster(t, true)
		d := dependOn(t, c.writer, c.parent)
		c.writer.runs(t, c.parent)
		if got := <-c.deletes(t); got.status != http.StatusConflict || got.body.Code != string(models.CodeBusy) {
			t.Errorf("delete = %d %+v, want 409 busy", got.status, got.body)
		}
		d.untouched(t)
	})
}
