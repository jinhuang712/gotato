package harness

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// A helper that is only starting as its parent is deleted never runs, and the
// spawn that starts it says why.
func TestADeleteStopsAHelperThatIsStarting(t *testing.T) {
	t.Parallel()
	starting, start := make(chan string, 1), make(chan struct{})
	letStart := sync.OnceFunc(func() { close(start) })
	parent := ""
	d := newDetachRig(t, func(c *testConfig) {
		c.Registry = pinsWith(func(session models.SessionID, _ string) (func(), error) {
			if id := string(session); id != parent {
				starting <- id
				<-start
			}
			return func() {}, nil
		})
	})
	t.Cleanup(letStart)
	parent = d.create(t.TempDir()).ID
	spawned := make(chan models.ToolResult, 1)
	go func() {
		use := models.ToolUse{SessionID: models.SessionID(parent), Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "hold", Mode: contract.SpawnModeNotify})}
		result, _ := d.h.runSpawn(t.Context(), use, nil)
		spawned <- result
	}()
	helper := <-starting

	deleted := make(chan int, 1)
	go func() {
		deleted <- d.do(http.MethodDelete, path(contract.RuntimeRouteSession, parent), nil, nil)
	}()
	select {
	case status := <-deleted:
		t.Fatalf("the delete answered %d while the helper was starting", status)
	case <-time.After(10 * pollEvery):
	}
	testkit.Eventually(t, "the stop of the helper", func() (stopped bool) {
		d.h.sessions.withRun(helper, func(run *inFlight) { stopped = run.stopped != nil })
		return stopped
	})
	letStart()
	select {
	case status := <-deleted:
		if status/100 != 2 {
			t.Errorf("delete = %d", status)
		}
	case <-time.After(testkit.HangLimit):
		d.release()
		t.Fatal("the delete waits for the work of the helper")
	}
	if result := <-spawned; !strings.Contains(result.SafeError, errDeletedAtStart.Message) {
		t.Errorf("the spawn = %+v, want it refused with %q", result, errDeletedAtStart.Message)
	}
	if d.h.isAdmitted(helper) {
		t.Error("the helper still runs")
	}
}

// A helper between two Runs is still at work: the delete of its parent waits
// until the Run that follows was ended and the helper let go.
func TestADeleteWaitsForAHelperBetweenTwoRuns(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(), nil)
	parent := r.create(t.TempDir()).ID
	helper, err := r.h.runner.CreateSession(t.Context(), host.CreateSessionRequest{Metadata: map[string]string{
		contract.SessionParent: parent, contract.SessionSpawnMode: contract.SpawnModeNotify,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.h.reserve(helper.ID); err != nil {
		t.Fatal(err)
	}
	letGo := sync.OnceFunc(func() { r.h.unreserve(helper.ID) })
	defer letGo()
	r.h.runStarted(helper.ID, "r1")
	r.h.runEnded(helper.ID, "r1")

	deleted := r.serveDelete(t.Context(), parent)
	select {
	case status := <-deleted:
		t.Fatalf("the delete answered %d while the helper was between two Runs", status)
	case <-time.After(10 * pollEvery):
	}
	r.h.runStarted(helper.ID, "r2")
	letGo()
	if status := <-deleted; status != http.StatusOK {
		t.Fatalf("delete = %d", status)
	}
	if _, err := r.h.runner.Record(t.Context(), helper.ID); !isNotFound(err) {
		t.Errorf("the helper is still stored: %v", err)
	}
}
