package host_test

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// slowRecap answers every request, and a Recap's ask once gate is closed. It
// counts the asks and says when the first one came.
type slowRecap struct {
	windowedEcho

	asks    atomic.Int32
	started chan struct{}
	gate    chan struct{}
	reply   models.Model
}

func (m *slowRecap) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	if !isAsk(request) {
		return m.windowedEcho.Stream(ctx, request)
	}
	if m.asks.Add(1) == 1 {
		close(m.started)
	}
	select {
	case <-m.gate:
		return m.reply.Stream(ctx, request)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// recapUnderWay is a Runner whose Session waits for the Recap of a compaction.
type recapUnderWay struct {
	runner *host.Runner
	model  *slowRecap
	st     *tallyStore
	id     string
}

// slowRecapRunner is a Runner whose Session is past its soft ceiling after two
// Runs of about 4K tokens, with the Recap of the compaction that follows under
// way. That compaction brings it under the ceiling.
func slowRecapRunner(t *testing.T) recapUnderWay {
	t.Helper()
	st := &tallyStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	model := &slowRecap{window: 200_000, tier: 6000, started: make(chan struct{}), gate: make(chan struct{}), reply: recapModel()}
	runner, err := host.New(host.Config{
		Store: testkit.AsStore(st), Instance: "a", DefaultAgent: "echo",
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: model, Compact: compaction.Compactor{Recap: compaction.ModelRecap{}}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	first := runOn(t, runner, "", strings.Repeat("one ", 2000))
	runOn(t, runner, first.SessionID, strings.Repeat("two ", 2000))
	waitChan(t, "the Recap", model.started)
	return recapUnderWay{runner: runner, model: model, st: st, id: first.SessionID}
}

// A message that cancels the compaction after a Run starts its own Run at once,
// and that Run's compaction ends with the Recap the first one had begun: the
// model is asked once. A notice before it changes nothing.
func TestARunGoesOnWithTheRecapItsMessageCut(t *testing.T) {
	t.Parallel()
	under := slowRecapRunner(t)
	runner, model, st, id := under.runner, under.model, under.st, under.id
	if _, err := runner.Notice(context.Background(), host.NoticeRequest{SessionID: id, Kind: "note", Text: "a fact"}); err != nil {
		t.Fatal(err)
	}
	done := startRun(t, runner, id, "three")
	// The third Run has started while the Recap is still being written.
	testkit.Eventually(t, "the third Run to start", func() bool { return count(storedKinds(t, testkit.AsStore(st), id), core.EventKindRunStarted) == 3 })
	close(model.gate)
	settled(t, done)
	if n := model.asks.Load(); n != 1 {
		t.Errorf("the model was asked for %d Recaps, want 1", n)
	}
	rec := viewOf(t, testkit.AsStore(st), id)
	if segments := rec.Segments(); len(segments) != 1 || segments[0].Recap == "" {
		t.Fatalf("Segments = %+v, want one with its Recap", segments)
	}
	if got := whysOf(t, testkit.AsStore(st), id); !slices.Equal(got, []core.CompactionWhy{core.CompactionWhyPastSoftCeiling}) {
		t.Errorf("compactions = %v", got)
	}
}

// A Stop while a Run waits for the Recap ends the Run at once. The compaction
// after it ends with the same Recap.
func TestAStopDuringTheRecapLeavesItToTheNextCompaction(t *testing.T) {
	t.Parallel()
	under := slowRecapRunner(t)
	runner, model, st, id := under.runner, under.model, under.st, under.id
	done := make(chan host.RunResponse, 1)
	go func() {
		// A Run stopped before its first model call returns the cancellation too.
		result, _ := runner.Run(context.Background(), host.RunRequest{SessionID: id, Prompt: "three"})
		done <- result
	}()
	testkit.Eventually(t, "the third Run to start", func() bool { return count(storedKinds(t, testkit.AsStore(st), id), core.EventKindRunStarted) == 3 })
	if err := runner.AbortSession(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if result := settled(t, done); result.Result.Status != core.RunStatusCanceled {
		t.Fatalf("the Run = %+v, want canceled", result.Result)
	}
	close(model.gate)
	testkit.Eventually(t, "a compaction", func() bool { return len(whysOf(t, testkit.AsStore(st), id)) == 1 })
	if n := model.asks.Load(); n != 1 {
		t.Errorf("the model was asked for %d Recaps, want 1", n)
	}
}

// A Recap under way is not used once the Session went back to before what it
// tells, and a Runner that closes ends it.
func TestARecapUnderWayEndsWithItsSession(t *testing.T) {
	t.Parallel()
	under := slowRecapRunner(t)
	runner, model, st, id := under.runner, under.model, under.st, under.id
	var second models.MessageID
	for _, message := range viewOf(t, testkit.AsStore(st), id).Messages() {
		if message.Role == models.RoleUser {
			second = message.ID
		}
	}
	if _, err := runner.Rewind(context.Background(), host.RewindRequest{SessionID: id, Before: second}); err != nil {
		t.Fatal(err)
	}
	close(model.gate)
	runOn(t, runner, id, strings.Repeat("other ", 2000))
	testkit.Eventually(t, "a compaction", func() bool { return len(whysOf(t, testkit.AsStore(st), id)) == 1 })
	if n := model.asks.Load(); n != 2 {
		t.Errorf("the model was asked for %d Recaps, want a second one after the Session went back", n)
	}

	runner = slowRecapRunner(t).runner
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		_ = runner.Close(context.Background())
	}()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("Close waits for a Recap under way")
	}
}
