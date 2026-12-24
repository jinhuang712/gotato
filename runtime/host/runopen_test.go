package host_test

import (
	"context"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
)

// tellingStore calls created with the ID of each new Record once it is stored,
// before the caller of Create knows.
type tellingStore struct {
	testkit.StoreParts

	created func(id string)
}

func (s *tellingStore) Create(ctx context.Context, id string, entries []record.Entry, summary record.Header) error {
	err := s.StoreParts.Create(ctx, id, entries, summary)
	if err == nil {
		s.created(id)
	}
	return err
}

// The ID of the Session that a Run makes can be read as soon as it is stored, so
// a change of it may come before the Run goes on. The Run holds the Session's
// lock by then: the change waits for the Run, and does not take its Session.
func TestAChangeOfASessionBeingMadeWaitsForItsRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := &tellingStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	runner := instanceRunner(t, testkit.AsStore(st), "instance-a", testkit.EchoModel{}, steadyLiveness)
	changed := make(chan error, 1)
	st.created = func(id string) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			changed <- runner.SetMetadata(ctx, id, map[string]string{"title": "early"})
		}()
		select {
		case <-done:
			t.Error("the change was written before the Run that makes the Session had it")
		case <-time.After(100 * time.Millisecond):
		}
	}
	response := runOn(t, runner, "", "one")
	if err := <-changed; err != nil {
		t.Fatalf("SetMetadata = %v, want it written once the Run lets it", err)
	}
	if got, _ := viewOf(t, testkit.AsStore(st), response.SessionID).Get("title"); got != "early" {
		t.Fatalf("title = %q, want the change", got)
	}
	runOn(t, runner, response.SessionID, "two")
}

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
	testkit.Receive(t, "the release of the first Run", release.entered)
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
