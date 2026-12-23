package harness

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// A helper that is only starting as its parent is deleted is stopped once it
// runs, and the delete does not wait for its work.
func TestADeleteStopsAHelperThatIsStarting(t *testing.T) {
	t.Parallel()
	starting, start := make(chan string, 1), make(chan struct{})
	letStart := sync.OnceFunc(func() { close(start) })
	parent := ""
	d := newDetachRig(t, func(c *testConfig) {
		c.Pin = func(session models.SessionID, _ string) (func(), error) {
			if id := string(session); id != parent {
				starting <- id
				<-start
			}
			return func() {}, nil
		}
	})
	t.Cleanup(letStart)
	parent = d.create(t.TempDir()).ID
	go func() {
		use := models.ToolUse{SessionID: models.SessionID(parent), Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "hold", Mode: contract.SpawnModeNotify})}
		_, _ = d.h.runSpawn(t.Context(), use, nil)
	}()
	helper := <-starting

	deleted := make(chan int, 1)
	go func() {
		deleted <- d.do(http.MethodDelete, path(contract.RuntimeRouteSession, parent), nil, nil)
	}()
	select {
	case status := <-deleted:
		t.Fatalf("the delete answered %d while the helper was starting", status)
	case <-time.After(2 * abortAgain):
	}
	letStart()
	select {
	case status := <-deleted:
		if status/100 != 2 {
			t.Errorf("delete = %d", status)
		}
	case <-time.After(5 * time.Second):
		d.release()
		t.Fatal("the delete waits for the work of the helper")
	}
	if d.h.isAdmitted(helper) {
		t.Error("the helper still runs")
	}
}
