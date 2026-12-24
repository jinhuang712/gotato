package host_test

import (
	"context"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
)

// A copy that a Run leaves in memory just after the Instance took a new name was
// claimed under the old one, whose writes are refused for good. The next Run
// loads the Session instead of failing on the copy.
func TestACopyClaimedUnderAnOldNameIsLoadedAgain(t *testing.T) {
	t.Parallel()
	faults := &faultStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	gate := newKindGate(testkit.AsStore(faults), core.EventKindSessionReleased)
	release := gate.holds[core.EventKindSessionReleased]
	runner := instanceRunner(t, testkit.AsStore(gate), "instance-a", testkit.EchoModel{}, host.Heartbeat{TTL: 300 * time.Millisecond, Wait: time.Second})
	before := runner.Instance()

	done := make(chan host.RunResponse, 1)
	go func() {
		response, _ := runner.Run(context.Background(), host.RunRequest{Prompt: "one"})
		done <- response
	}()
	waitChan(t, "the release of the first Run", release.entered)
	faults.fail("Beat", true)
	testkit.Eventually(t, "the Instance to lapse", runner.Lapsed)
	// The row must be past its TTL in the store too, or the next beat renews it.
	testkit.Eventually(t, "the row to expire", func() bool {
		state, err := faults.Instance(context.Background(), before)
		return err == nil && !state.Alive
	})
	faults.fail("Beat", false)
	testkit.Eventually(t, "the Instance to take a new name", func() bool { return runner.Instance() != before })
	close(release.proceed)
	first := <-done
	if runner.WarmSessions() != 1 {
		t.Fatalf("warm Sessions = %d after the first Run, want its copy", runner.WarmSessions())
	}
	runOn(t, runner, first.SessionID, "two")
}
