package harness

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/schedule"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// serversFor asks for the MCP servers of a Session, by name.
func (r *rig) serversFor(id string) map[string]contract.SessionMCPServer {
	r.t.Helper()
	var list contract.SessionMCPServerList
	if status := r.do(http.MethodGet, sessionServersRoute(id), nil, &list); status != http.StatusOK {
		r.t.Fatalf("the servers of %s = %d", id, status)
	}
	return serversByName(list)
}

// switchServer turns a server off or on for a Session.
func (r *rig) switchServer(id, name string, off bool) (int, map[string]contract.SessionMCPServer) {
	r.t.Helper()
	var list contract.SessionMCPServerList
	status := r.do(http.MethodPost, sessionServersRoute(id), contract.SetSessionMCPServer{Name: name, Off: off}, &list)
	return status, serversByName(list)
}

func sessionServersRoute(id string) string {
	return strings.ReplaceAll(contract.RouteSessionMCPServers, "{id}", id)
}

func serversByName(list contract.SessionMCPServerList) map[string]contract.SessionMCPServer {
	out := map[string]contract.SessionMCPServer{}
	for _, server := range list.Servers {
		out[server.Name] = server
	}
	return out
}

// A server that is off for a Session leaves its next request, and is not even
// asked for its tools; no other Session loses it, and it comes back.
func TestAServerIsOffForOneSessionAlone(t *testing.T) {
	t.Parallel()
	fix, more := newFakeServer(echoTool{}), newFakeServer(echoTool{})
	fix.process = &contract.MCPProcess{PID: 7, MemoryBytes: 1 << 20}
	model := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) { return testkit.Text("done"), nil })
	r, _ := mcpRig(t, map[string]*fakeServer{"fix": fix, "more": more}, withModel(model))
	one, other := r.create(t.TempDir()), r.create(t.TempDir())
	if status, servers := r.switchServer(one.ID, "fix", true); status != http.StatusOK || !servers["fix"].Off || servers["more"].Off {
		t.Fatalf("turning fix off = %d and %+v", status, servers)
	}
	expect := func(what, id string, nth int, want ...string) {
		t.Helper()
		r.completes(id, contract.Prompt{Text: what}, nth)
		if got := serverTools(lastOfAll(model)); !slices.Equal(got, want) {
			t.Errorf("%s: the model is told of %q, want %q", what, got, want)
		}
	}
	expect("off before the first Run", one.ID, 1, "more.echo")
	if fix.lists.Load() != 0 {
		t.Error("a server that is off was started")
	}
	expect("the other Session", other.ID, 1, "fix.echo", "more.echo")
	r.switchServer(one.ID, "fix", false)
	expect("on again", one.ID, 2, "fix.echo", "more.echo")
	r.switchServer(one.ID, "more", true)
	expect("off after it was told of", one.ID, 3, "fix.echo")
	if got := offerNotices(lastOfAll(model), "no longer: more.echo"); got != 1 {
		t.Errorf("the model was told %d times that more.echo went, want once", got)
	}
	servers := r.serversFor(one.ID)
	if !servers["more"].Off || servers["fix"].Off || servers["more"].Disabled {
		t.Errorf("the servers of the Session = %+v", servers)
	}
	if got := servers["fix"].Process; got == nil || got.PID != 7 || servers["more"].Process != nil {
		t.Errorf("the processes of the servers are %+v and %+v, want that of fix alone", got, servers["more"].Process)
	}
	// What the model read of a server stays in its context after the switch.
	if fixed, gone := servers["fix"].Told["echo"], servers["more"].Told["echo"]; fixed == 0 || gone == 0 {
		t.Errorf("the definitions take %d and %d tokens, want some of both", fixed, gone)
	}
	if r.serversFor(other.ID)["more"].Off {
		t.Error("the other Session lost the server too")
	}
}

// The switch works while a Run goes: its next Turn has not the tools of a
// server turned off, and has those of one turned on.
func TestAServerIsSwitchedWhileARunGoes(t *testing.T) {
	t.Parallel()
	var r *rig
	var id string
	model := testkit.NewFuncModel(func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		switch len(testkit.ToolResults(req)) {
		case 0:
			r.switchServer(id, "fix", true)
			r.switchServer(id, "late", false)
			return testkit.ToolCalls(models.ToolCall{ID: "look", ToolID: "probe", Arguments: []byte(`{}`)}), nil
		case 1:
			return testkit.ToolCalls(through(t, "gone", "fix.echo", map[string]any{"text": "gone"}), through(t, "came", "late.echo", map[string]any{"text": "here"})), nil
		}
		return testkit.Text("done"), nil
	})
	r, _ = mcpRig(t, map[string]*fakeServer{"fix": newFakeServer(echoTool{}), "late": newFakeServer(echoTool{})}, withModel(model))
	id = r.create(t.TempDir()).ID
	r.switchServer(id, "late", true)
	r.completes(id, contract.Prompt{Text: "go"}, 1)
	requests := model.Requests()
	if got := serverTools(requests[0]); !slices.Equal(got, []string{"fix.echo"}) {
		t.Errorf("the first Turn tells of %q", got)
	}
	if got := serverTools(requests[1]); !slices.Equal(got, []string{"late.echo"}) {
		t.Errorf("the Turn after the switch tells of %q", got)
	}
	last := requests[len(requests)-1]
	if got := toolResultError(last, "gone"); got == "" || strings.HasPrefix(got, "echo:") {
		t.Errorf("a call of a tool that is off answered %q, want a failure", got)
	}
	if got := toolResultText(last, "came"); got != "echo: here" {
		t.Errorf("a call of a tool that was turned on answered %q", got)
	}
	for i, next := range requests[1:] {
		checkGrows(t, "a request after a switch", requests[i], next)
	}
}

// A fork and a helper have the servers of the Session they come from, and
// another Daemon reads the switch from the store.
func TestTheSwitchOfAServerIsKept(t *testing.T) {
	t.Parallel()
	servers := map[string]*fakeServer{"fix": newFakeServer(echoTool{})}
	model := testkit.NewFuncModel(func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		if strings.Contains(testkit.UserText(req), "delegate") && len(testkit.ToolResults(req)) == 0 {
			return testkit.ToolCalls(spawnOf(t, "c1", contract.SpawnArgs{Prompt: "help", Mode: contract.SpawnModeNotify})), nil
		}
		return testkit.Text("done"), nil
	})
	r, _ := mcpRig(t, servers, withModel(model))
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	r.switchServer(s.ID, "fix", true)
	if !r.serversFor(r.fork(s.ID, "").ID)["fix"].Off || !r.serversFor(r.fork(s.ID, "first").ID)["fix"].Off {
		t.Error("a fork has the server that is off")
	}
	r.completes(s.ID, contract.Prompt{Text: "delegate"}, 2)
	helpers := r.helpersOf(s.ID)
	if len(helpers) != 1 || !r.serversFor(helpers[0].ID)["fix"].Off {
		t.Errorf("of the helpers %+v one has the server that is off", helpers)
	}
	if got := r.session(s.ID); got.Metadata[contract.SessionMCPOff] != "" || !slices.Equal(got.MCPOff, []string{"fix"}) {
		t.Errorf("the Session is listed with %v off and the metadata %v", got.MCPOff, got.Metadata)
	}
	dropFacts(r.h, s.ID)
	if !r.serversFor(s.ID)["fix"].Off {
		t.Error("the switch is not in the store")
	}
}

func TestTheSwitchOfAServerRefuses(t *testing.T) {
	t.Parallel()
	r, provider := mcpRig(t, map[string]*fakeServer{"fix": newFakeServer(echoTool{})}, withModel(testkit.NewFakeModel()))
	s := r.create("")
	if status, _ := r.switchServer(s.ID, "none", true); status != http.StatusNotFound {
		t.Errorf("an unknown server = %d", status)
	}
	if status := r.do(http.MethodGet, sessionServersRoute("missing"), nil, nil); status != http.StatusNotFound {
		t.Errorf("the servers of an unknown Session = %d", status)
	}
	if status, _ := r.switchServer("missing", "fix", true); status != http.StatusNotFound {
		t.Errorf("an unknown Session = %d", status)
	}
	r.switchServer(s.ID, "fix", true)
	provider.edit(nil)
	if status, servers := r.switchServer(s.ID, "fix", false); status != http.StatusOK || len(servers) != 0 {
		t.Errorf("turning on a server that left the file = %d and %+v", status, servers)
	}
}

// readRecords counts how often a Record is read.
type readRecords struct {
	*store.MemoryStore

	reads atomic.Int32
}

func (r *readRecords) Load(ctx context.Context, id string) (record.Loaded, error) {
	r.reads.Add(1)
	return r.MemoryStore.Load(ctx, id)
}

// With no server to show, looking at those of a Session reads no more of its
// Record than without MCP, and asks for no process. A Client that shows them
// looks every few seconds.
func TestLookingAtNoServersReadsNoHistory(t *testing.T) {
	t.Parallel()
	look := func(provider ToolProvider) int32 {
		t.Helper()
		records := &readRecords{MemoryStore: store.NewMemoryStore()}
		r := newRig(t, nil, func(c *testConfig) {
			withModel(testkit.NewFakeModel(testkit.Text("done")))(c)
			c.Store, c.ToolProvider = store.Store{Records: records, Liveness: records}, provider
		})
		s := r.create(t.TempDir())
		r.completes(s.ID, contract.Prompt{Text: "hi"}, 1)
		before := records.reads.Load()
		r.serversFor(s.ID)
		return records.reads.Load() - before
	}
	none, one := newFakeProvider(t, nil), newFakeProvider(t, map[string]*fakeServer{"fix": newFakeServer(echoTool{})})
	without, empty, shown := look(nil), look(none), look(one)
	if empty != without || none.measured.Load() != 0 {
		t.Errorf("with no server the Record was read %d times and the processes %d, want %d and 0", empty, none.measured.Load(), without)
	}
	if shown <= without || one.measured.Load() != 1 {
		t.Errorf("with a server the Record was read %d times and the processes %d, want more than %d and 1", shown, one.measured.Load(), without)
	}
}

// What a schedule starts has the servers of the Session that made it as they
// are when it fires, whether it begins afresh or from that Session's context.
func TestAScheduledSessionHasTheSwitchOfItsParent(t *testing.T) {
	t.Parallel()
	r, _ := mcpRig(t, map[string]*fakeServer{"fix": newFakeServer(echoTool{})}, withModel(testkit.NewFakeModel(testkit.Text("done"))))
	parent := r.create(t.TempDir())
	r.completes(parent.ID, contract.Prompt{Text: "first"}, 1)
	model, effort, err := r.h.choose(r.h.setup(), facts{}, contract.Prompt{})
	if err != nil {
		t.Fatal(err)
	}
	for _, off := range []bool{true, false} {
		r.switchServer(parent.ID, "fix", off)
		for _, from := range []string{contract.SpawnContextFresh, contract.SpawnContextFork} {
			for _, mode := range []string{contract.SpawnModeNotify, contract.SpawnModeDetach} {
				entry := schedule.Entry{ID: "s1", ParentSession: parent.ID, Context: from, Mode: mode, Model: model, Effort: effort}
				launch, err := r.h.scheduledLaunch(entry)
				if err != nil {
					t.Fatalf("%s, %s: %v", from, mode, err)
				}
				child, err := r.h.createSpawnedSession(t.Context(), launch)
				if err != nil {
					t.Fatalf("%s, %s: %v", from, mode, err)
				}
				if got := r.serversFor(child.ID)["fix"].Off; got != off {
					t.Errorf("%s, %s: the server is off = %v, want %v as for the parent", from, mode, got, off)
				}
			}
		}
	}
}

// scheduleRig is a Daemon with a clock of its own and the MCP servers fix, more
// and late, whose data another one can take over.
type scheduleRig struct {
	*rig

	clk     *fakeClock
	dir     string
	servers map[string]*fakeServer
}

func newScheduleRig(t *testing.T, dir string, clk *fakeClock) *scheduleRig {
	t.Helper()
	servers := map[string]*fakeServer{"fix": newFakeServer(echoTool{}), "more": newFakeServer(echoTool{}), "late": newFakeServer(echoTool{})}
	model := testkit.NewFuncModel(func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		for _, from := range []string{contract.SpawnContextFresh, contract.SpawnContextFork} {
			if strings.Contains(testkit.UserText(req), "plan "+from) && len(testkit.ToolResults(req)) == 0 {
				return testkit.ToolCalls(spawnOf(t, "c1", contract.SpawnArgs{Prompt: "tick", Every: "5m", Mode: contract.SpawnModeDetach, Context: from})), nil
			}
		}
		return testkit.Text("done"), nil
	})
	r, _ := mcpRig(t, servers, func(c *testConfig) {
		withModel(model)(c)
		c.DataDir = dir
	})
	r.h.setClock(clk.now)
	return &scheduleRig{rig: r, clk: clk, dir: dir, servers: servers}
}

// planned makes a Session with off off that schedules a detached Session every
// five minutes, and returns its ID.
func (r *scheduleRig) planned(from string, off ...string) string {
	r.t.Helper()
	id := r.create(r.t.TempDir()).ID
	for _, name := range off {
		r.switchServer(id, name, true)
	}
	r.completes(id, contract.Prompt{Text: "plan " + from}, 1)
	return id
}

// schedule is the one schedule there is.
func (r *scheduleRig) schedule() contract.ScheduleInfo {
	r.t.Helper()
	list, err := r.h.orch.sched.list()
	if err != nil || len(list) != 1 {
		r.t.Fatalf("the schedules are %+v, err=%v, want one", list, err)
	}
	return list[0]
}

// keptOff is what the file holds as off for the one schedule there is.
func (r *scheduleRig) keptOff() []string {
	r.t.Helper()
	items, err := r.h.orch.sched.book.Read()
	entry := items[r.schedule().ID]
	if entry == nil {
		r.t.Fatalf("the schedule is not in the file: %v", err)
	}
	return entry.MCPOff
}

// firesWithout lets the schedule fire once, and checks that what it starts has
// the servers of off, and no other, off and that none of them was started.
func (r *scheduleRig) firesWithout(when string, off ...string) {
	r.t.Helper()
	before := map[string]int32{}
	for name, server := range r.servers {
		before[name] = server.lists.Load()
	}
	last := r.schedule()
	r.clk.set(r.clk.now().Add(6 * time.Minute))
	r.h.orch.sched.poke()
	testkit.Eventually(r.t, "the schedule to fire "+when, func() bool {
		now := r.schedule()
		return now.RunCount == last.RunCount+1 && now.LastSessionID != last.LastSessionID && intervalFiringEnded(r.h.orch.sched)
	})
	child := r.schedule().LastSessionID
	if got := r.session(child).MCPOff; !slices.Equal(got, off) {
		r.t.Errorf("%s: %q are off for the scheduled Session, want %q", when, got, off)
	}
	for name, server := range r.servers {
		if started, want := server.lists.Load() > before[name], !slices.Contains(off, name); started != want {
			r.t.Errorf("%s: the server %s was started = %v, want %v", when, name, started, want)
		}
	}
}

func (r *scheduleRig) deletes(id string) {
	r.t.Helper()
	if status := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, id), nil, nil); status != http.StatusOK {
		r.t.Fatalf("delete = %d, want 200", status)
	}
}

// A detached schedule follows the switches of the Session that made it while
// that Session is there, and keeps the last of them once it is deleted, for the
// next Daemon too.
func TestADetachedScheduleKeepsTheSwitchesOfADeletedSession(t *testing.T) {
	t.Parallel()
	for _, from := range []string{contract.SpawnContextFresh, contract.SpawnContextFork} {
		t.Run(from, func(t *testing.T) {
			t.Parallel()
			r := newScheduleRig(t, t.TempDir(), &fakeClock{cur: time.Now()})
			parent := r.planned(from, "fix")
			r.firesWithout("as it was made", "fix")
			r.switchServer(parent, "fix", false)
			r.switchServer(parent, "more", true)
			r.firesWithout("after a switch", "more")
			r.switchServer(parent, "late", true)
			r.deletes(parent)
			if got := r.keptOff(); !slices.Equal(got, []string{"late", "more"}) {
				t.Errorf("the file keeps %q off, want late and more", got)
			}
			r.firesWithout("after the delete", "late", "more")
			if err := r.h.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
			next := newScheduleRig(t, r.dir, r.clk)
			next.firesWithout("in the next Daemon", "late", "more")
		})
	}
}

// Servers that were turned on again before the delete are on after it.
func TestADetachedScheduleKeepsThatNoServerIsOff(t *testing.T) {
	t.Parallel()
	r := newScheduleRig(t, t.TempDir(), &fakeClock{cur: time.Now()})
	parent := r.planned(contract.SpawnContextFresh, "fix")
	r.switchServer(parent, "fix", false)
	r.deletes(parent)
	r.firesWithout("after the delete")
}

// A delete keeps the switches another Daemon on the same data made, which this
// one has not read yet.
func TestADetachedScheduleKeepsTheSwitchesOfAnotherDaemon(t *testing.T) {
	t.Parallel()
	dir, clk := t.TempDir(), &fakeClock{cur: time.Now()}
	// The other Daemon starts before there is a schedule, so it fires none.
	r, other := newScheduleRig(t, dir, clk), newScheduleRig(t, dir, clk)
	parent := r.planned(contract.SpawnContextFresh, "fix")
	for name, off := range map[string]bool{"fix": false, "more": true} {
		if status, _ := other.switchServer(parent, name, off); status != http.StatusOK {
			t.Fatalf("switching %s in the other Daemon = %d", name, status)
		}
	}
	if f, ok := r.h.sessions.factsOf(parent); !ok || !slices.Equal(f.mcpOff, []string{"fix"}) {
		t.Fatalf("this Daemon holds %q off (%v), want the old fix", f.mcpOff, ok)
	}
	r.deletes(parent)
	if got := r.keptOff(); !slices.Equal(got, []string{"more"}) {
		t.Errorf("the file keeps %q off, want more", got)
	}
	r.firesWithout("after the delete", "more")
}

// A Session that goes without the Daemon's delete, or whose delete is canceled
// or finds nothing, leaves its schedule the servers that were off when it was
// made.
func TestADetachedScheduleOfALostSessionKeepsWhatWasOffAtFirst(t *testing.T) {
	t.Parallel()
	r := newScheduleRig(t, t.TempDir(), &fakeClock{cur: time.Now()})
	parent := r.planned(contract.SpawnContextFresh, "fix")
	r.switchServer(parent, "more", true)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	answersCanceled(t, r.serveDelete(canceled, parent))
	if got := r.keptOff(); !slices.Equal(got, []string{"fix"}) {
		t.Errorf("after a canceled delete the file keeps %q off, want fix", got)
	}
	if err := r.h.Runner().DeleteSession(t.Context(), parent); err != nil {
		t.Fatal(err)
	}
	testkit.Eventually(t, "the Daemon to forget the Session", func() bool {
		_, ok := r.h.sessions.factsOf(parent)
		return !ok
	})
	if status := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, parent), nil, nil); status != http.StatusNotFound {
		t.Errorf("delete of a Session that is gone = %d, want 404", status)
	}
	r.firesWithout("after the Session went", "fix")
}

// A schedule an earlier version wrote names no servers: it loads, and fires with
// every server once its Session is gone.
func TestAScheduleWithoutKeptSwitchesFires(t *testing.T) {
	t.Parallel()
	dir, clk := t.TempDir(), &fakeClock{cur: time.Now()}
	writeFile(t, dir, schedule.File, `[{"id":"sched-old","kind":"interval","expr":"5m","prompt":"tick","mode":"detach","context":"fresh",
		"parent_session":"gone","model":"anthropic/claude-opus-5-5","effort":"low","created_at":"2026-01-02T03:04:05Z",
		"next_run_at":"`+clk.now().Add(5*time.Minute).Format(time.RFC3339)+`","run_count":0,"enabled":true,"collab_group":"g"}]`)
	r := newScheduleRig(t, dir, clk)
	if got := r.keptOff(); got != nil {
		t.Errorf("the schedule has %q off, want none", got)
	}
	r.firesWithout("written by an earlier version")
}
