package harness

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/fsname"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// newDetachDesk is two Daemons on one data directory that know each other.
func newDetachDesk(t *testing.T) (a, b *detachRig) {
	t.Helper()
	// A socket's path has a limit that t.TempDir passes.
	run, err := os.MkdirTemp("/tmp", "gd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(run) })
	dir := t.TempDir()
	return newDeskDaemon(t, dir, run, "a", nil, "b"), newDeskDaemon(t, dir, run, "b", nil, "a")
}

// newDeskDaemon is a Daemon on the data directory dir, on the socket own in run,
// that knows the others there.
func newDeskDaemon(t *testing.T, dir, run, own string, pins Registry, others ...string) *detachRig {
	t.Helper()
	for i, other := range others {
		others[i] = filepath.Join(run, other)
	}
	tasks := &fakeTasks{}
	d := newDetachRig(t, func(c *testConfig) {
		c.DataDir, c.Tasks, c.Registry = dir, tasks, pins
		c.Peers = func() []string { return others }
	})
	listener, err := net.Listen("unix", filepath.Join(run, own))
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: d.h.Handler(), ReadHeaderTimeout: testkit.HangLimit}
	go func() { _ = server.Serve(listener) }()
	d.leaves, d.tasks = func() { _ = server.Close() }, tasks
	t.Cleanup(d.leaves)
	return d
}

// close ends the Daemon as its process does: nobody reaches it any more, and then
// its Runs are stopped.
func (d *detachRig) close() {
	d.t.Helper()
	d.leaves()
	ctx, cancel := context.WithTimeout(context.Background(), testkit.HangLimit)
	defer cancel()
	if err := d.h.Close(ctx); err != nil {
		d.t.Fatal(err)
	}
}

// works starts a Run of the Session that goes on until release.
func (d *detachRig) works(id string) {
	d.t.Helper()
	if status, code := d.prompt(id, contract.Prompt{Text: "work\nhold"}); status != http.StatusAccepted {
		d.t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(d.t, "the Run", func() bool { return d.h.Runner().ActiveRuns() > 0 && d.h.sessions.runOf(id) != "" })
}

// A stop that the person made in one Daemon holds in the other, whose helper then
// wakes nobody and whose Agents send nothing there.
func TestAStopInOneDaemonHoldsInTheOther(t *testing.T) {
	t.Parallel()
	a, b := newDetachDesk(t)
	parent := a.create(t.TempDir()).ID
	child := a.spawn(parent, contract.SpawnArgs{Prompt: "work\nhold", Mode: contract.SpawnModeNotify})
	b.works(parent)
	if code := b.stop(parent); code/100 != 2 {
		t.Fatalf("stop = %d", code)
	}
	testkit.Eventually(t, "the stop", func() bool {
		return !b.h.isAdmitted(parent) && b.metadata(parent)[contract.SessionHumanStopped] == metadataTrue
	})
	a.h.look(t.Context())
	req, _ := validateSend(child, contract.SendArgs{To: parent, Message: "more"})
	if sent, _ := a.h.dispatchSend(t.Context(), child, req); sent.Status != models.ToolResultStatusFailed {
		t.Errorf("a message to the stopped Session = %+v, want a refusal", sent)
	}
	a.release()
	a.ended(child)
	testkit.Eventually(t, "the report to be settled", func() bool { return a.h.reports.pending(parent) == 0 })
	if got := a.callbacks(parent); len(got) != 0 {
		t.Errorf("the stopped parent was woken with the reports of %q", got)
	}
	if got := a.metadata(parent)[contract.SessionHumanStopped]; got != metadataTrue {
		t.Errorf("the store says of the stop %q", got)
	}
}

// A stop that comes after an Agent was found free to write, and before its Run
// starts, refuses that Run and stays. The person's own Run takes it back.
func TestOnlyThePersonsRunTakesTheirStopBack(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	id := r.create(t.TempDir()).ID
	r.h.stopByPerson(t, id)
	r.h.keep(id, nil)
	sent, err := r.h.sayFromAgent(t.Context(), id, contract.Sender{Kind: contract.SenderAgent, ID: "someone"}, host.MessageKindSteer, "more")
	if sent.started != nil || !models.IsCode(err, models.CodeInvalidState) || !models.NotRun(err) {
		t.Errorf("the Run of an Agent = %v, %v, want it refused", sent.started, err)
	}
	if got := r.metadata(id)[contract.SessionHumanStopped]; got != metadataTrue {
		t.Fatalf("the store says of the stop %q", got)
	}
	r.completes(id, contract.Prompt{Text: "go on"}, 1)
	if got := r.metadata(id)[contract.SessionHumanStopped]; got != "" {
		t.Errorf("after the person's Run the store says %q", got)
	}
}

// heartbeatOfATest has a Daemon that crashed count as alive for a moment only.
const heartbeatOfATest = 2 * time.Second

// crashed starts a Daemon on what the data directory dir held at this moment, as
// after the one that writes there was killed.
func crashed(t *testing.T, dir string) *detachRig {
	t.Helper()
	var left string
	// A write replaces a file with a temporary one, so a copy that ran into one is
	// no moment of the directory.
	testkit.Eventually(t, "a copy with no write in it", func() bool {
		left = t.TempDir()
		err := os.CopyFS(left, os.DirFS(dir))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		return err == nil
	})
	return newDetachRig(t, func(c *testConfig) { c.DataDir = left })
}

// The next Daemon ends the Run of a background helper that a killed one left, and
// its parent hears of it, though nobody asks for either: also when the parent was
// at work itself, with the report in its queue.
func TestTheHelpersOfADaemonThatCrashedReport(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]func(d *detachRig, parent string) (helper string){
		"the helper was at work": func(d *detachRig, parent string) string {
			child := d.spawn(parent, contract.SpawnArgs{Prompt: "work\nhold", Mode: contract.SpawnModeNotify})
			testkit.Eventually(d.t, "the helper's Run", func() bool { return d.h.sessions.runOf(child) != "" })
			return child
		},
		"its report was in the queue": func(d *detachRig, parent string) string {
			d.works(parent)
			child := d.spawn(parent, contract.SpawnArgs{Prompt: "quick", Mode: contract.SpawnModeNotify})
			testkit.Eventually(d.t, "the report", func() bool { return d.h.reports.waits(child) })
			return child
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			d := newDetachRig(t, func(c *testConfig) {
				c.DataDir = dir
				c.Heartbeat = host.Heartbeat{TTL: heartbeatOfATest}
			})
			parent := d.create(t.TempDir()).ID
			child := leave(d, parent)
			next := crashed(t, dir)
			testkit.Eventually(t, "the report", func() bool { return len(next.reported(parent)) > 0 })
			if got := next.callbacks(parent); !slices.Equal(got, []string{child}) {
				t.Errorf("the parent read the reports of %q, want that of %s", got, child)
			}
			testkit.Eventually(t, "the helper is marked", func() bool { return next.metadata(child)[contract.SessionNotified] == metadataTrue })
			if got := next.runsEnded(child, core.RunStatusFailed) + next.runsEnded(child, core.RunStatusCompleted); got != 1 {
				t.Errorf("%d Runs of the helper ended, want its one", got)
			}
		})
	}
}

// A Daemon that ends beside another leaves the reports of its helpers to that one,
// which needs no Run of the parent to give them, also when it was gone from the
// desk before its Runs were over.
func TestTheHelpersOfADaemonThatEndsReportInTheOther(t *testing.T) {
	t.Parallel()
	for name, lingers := range map[string]bool{"its Runs end with it": false, "its Runs end later": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, b := newDetachDesk(t)
			parent := a.create(t.TempDir()).ID
			child := a.spawn(parent, contract.SpawnArgs{Prompt: "work\nhold", Mode: contract.SpawnModeNotify})
			testkit.Eventually(t, "the other to see it", func() bool { b.h.look(t.Context()); return b.h.runElsewhere(child).socket != "" })
			if lingers {
				a.leaves()
				testkit.Eventually(t, "the other to wait for the Run", func() (waits bool) {
					b.h.sessions.read(child, func(e *sessionEntry) { waits = e.waiting })
					return waits
				})
			}
			a.close()
			// It was seen, and says that it is gone: two looks for the one report.
			b.h.look(t.Context())
			b.lookedAround()
			testkit.Eventually(t, "the report", func() bool { return len(b.reported(parent)) > 0 })
			if got := b.callbacks(parent); !slices.Equal(got, []string{child}) {
				t.Errorf("the parent read the reports of %q, want that of %s", got, child)
			}
		})
	}
}

// Two Daemons that stay both find the report of a third that went. While one gives
// it the other neither waits nor gives it too, and keeps it: it is read once, also
// when the first one could not give it after all.
func TestTwoDaemonsThatStayGiveAReportOnce(t *testing.T) {
	t.Parallel()
	for name, failure := range map[string]error{"the first gives it": nil, "the first cannot": errors.New("no pin")} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// A socket's path has a limit that t.TempDir passes.
			run, err := os.MkdirTemp("/tmp", "gt")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(run) })
			dir := t.TempDir()
			var parent atomic.Pointer[string]
			var held atomic.Bool
			giving, proceed := make(chan string, 1), make(chan struct{})
			// The first Run of the parent is that of its report, and is held as it starts.
			holds := func(own string) Registry {
				return pinsWith(func(session models.SessionID, _ string) (func(), error) {
					if id := parent.Load(); id == nil || *id != string(session) || !held.CompareAndSwap(false, true) {
						return nil, nil
					}
					giving <- own
					<-proceed
					return nil, failure
				})
			}
			stay := map[string]*detachRig{
				"a": newDeskDaemon(t, dir, run, "a", holds("a"), "b", "went"),
				"b": newDeskDaemon(t, dir, run, "b", holds("b"), "a", "went"),
			}
			went := newDeskDaemon(t, dir, run, "went", nil, "a", "b")
			goOn := sync.OnceFunc(func() { close(proceed) })
			t.Cleanup(goOn)
			id := went.create(t.TempDir()).ID
			parent.Store(&id)
			child := went.spawn(id, contract.SpawnArgs{Prompt: "work\nhold", Mode: contract.SpawnModeNotify})
			testkit.Eventually(t, "the helper's Run to be stored", func() bool {
				return slices.ContainsFunc(went.storedOf(child), func(e core.Event) bool { _, began := e.(core.RunStarted); return began })
			})
			went.close()

			first := testkit.Receive(t, "one to give the report", giving)
			other := map[string]string{"a": "b", "b": "a"}[first]
			// The other looked before the first began, so it takes the parent to be at rest.
			tried := make(chan struct{})
			go func() {
				defer close(tried)
				stay[other].h.deliverFound(child, id, core.RunStatusCanceled, "stopped")
			}()
			testkit.Eventually(t, "the other to come to the report", func() bool {
				select {
				case <-tried:
					return true
				default:
					return stay[other].h.reports.pending(id) > 0
				}
			})
			if !stay[other].owed(child) {
				t.Error("the other gives the report that the first is giving, want it kept")
			}
			goOn()
			testkit.Receive(t, "the other to be done with the report", tried)
			stay[first].lookedAround()
			stay[other].h.reconcilePendingNotifies("")
			testkit.Eventually(t, "the helper is marked", func() bool { return stay[first].metadata(child)[contract.SessionNotified] == metadataTrue })
			stay[first].callbacks(id)
			if got := stay[other].callbacks(id); !slices.Equal(got, []string{child}) {
				t.Errorf("the parent read the reports of %q, want that of %s once", got, child)
			}
			if _, err := os.Stat(filepath.Join(dir, scopeLockDir, "report-"+fsname.Encode(child)+".lock")); err != nil {
				t.Errorf("the lock of the report: %v", err)
			}
		})
	}
}
