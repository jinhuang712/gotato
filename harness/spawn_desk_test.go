package harness

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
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
	daemon := func(own, other string) *detachRig {
		d := newDetachRig(t, func(c *testConfig) {
			c.DataDir = dir
			c.Peers = func() []string { return []string{filepath.Join(run, other)} }
		})
		listener, err := net.Listen("unix", filepath.Join(run, own))
		if err != nil {
			t.Fatal(err)
		}
		server := &http.Server{Handler: d.h.Handler(), ReadHeaderTimeout: testkit.HangLimit}
		go func() { _ = server.Serve(listener) }()
		t.Cleanup(func() { _ = server.Close() })
		return d
	}
	return daemon("a", "b"), daemon("b", "a")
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
	_, started, err := r.h.sayFromAgent(t.Context(), id, host.MessageKindSteer, "more")
	if started != nil || !models.IsCode(err, models.CodeInvalidState) || !models.NotRun(err) {
		t.Errorf("the Run of an Agent = %v, %v, want it refused", started, err)
	}
	if got := r.metadata(id)[contract.SessionHumanStopped]; got != metadataTrue {
		t.Fatalf("the store says of the stop %q", got)
	}
	r.completes(id, contract.Prompt{Text: "go on"}, 1)
	if got := r.metadata(id)[contract.SessionHumanStopped]; got != "" {
		t.Errorf("after the person's Run the store says %q", got)
	}
}
