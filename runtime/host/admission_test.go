package host_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
)

func TestSessionIsSingleFlightRejectPolicy(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	model := testkit.NewFakeModel(testkit.Text("slow"))
	model.Block = block
	runner, _ := newRunner(t, profile.AgentProfile{Name: "slow", Model: model})
	ctx := context.Background()
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "slow"})

	var wg sync.WaitGroup
	wg.Go(func() {
		_, _ = runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "first"})
	})
	testkit.Eventually(t, "a model call", func() bool { return model.Calls() == 1 })
	// The Run holds the Session lock; a second Run is rejected, not queued.
	_, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "second"})
	if !errors.Is(err, host.ErrBusy) && !models.IsCode(err, models.CodeBusy) {
		t.Fatalf("second run err = %v, want busy", err)
	}
	close(block)
	wg.Wait()
}

func TestWaitPolicyQueuesAndAbortSessionAborts(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	model := testkit.NewFakeModel(testkit.Text("slow"))
	model.Block = block
	store := testkit.MemStore()
	runner, err := host.New(host.Config{
		Store:    store,
		Profiles: registry(t, profile.AgentProfile{Name: "slow", Model: model}), DefaultAgent: "slow",
		Bounds: host.Bounds{Queue: host.QueuePolicyWait}, Admitter: host.Limits{MaxActiveRuns: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "slow"})

	firstDone := make(chan host.RunResponse, 1)
	go func() {
		result, _ := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "first"})
		firstDone <- result
	}()
	// Wait until the Run reached the Model so cancellation exercises the
	// settled-canceled path instead of racing the initial Session load.
	testkit.Eventually(t, "a model call", func() bool { return model.Calls() == 1 })
	if err := runner.AbortSession(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	// Canceling the first run settles it as canceled and frees the lock.
	first := <-firstDone
	if first.Result.Status != core.RunStatusCanceled {
		t.Fatalf("first status = %s err=%v", first.Result.Status, first.Result.Error)
	}
	close(block)
	second, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "second"})
	if err != nil || second.Result.Status != core.RunStatusCompleted {
		t.Fatalf("second = %+v err=%v", second, err)
	}
	// Capacity is exercised in TestCapacityAndDrain; a run on a free session
	// still succeeds here.
	if _, err := runner.Run(ctx, host.RunRequest{Prompt: "x"}); err != nil {
		t.Fatal(err)
	}
}

func TestQueuedRunIsCancelable(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	model := testkit.NewFakeModel(testkit.Text("slow"))
	model.Block = block
	runner, _ := host.New(host.Config{
		Store:    testkit.MemStore(),
		Profiles: registry(t, profile.AgentProfile{Name: "slow", Model: model}), DefaultAgent: "slow",
		Bounds: host.Bounds{Queue: host.QueuePolicyWait}, Admitter: host.Limits{MaxActiveRuns: 4},
	})
	ctx := context.Background()
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "slow"})

	go func() { _, _ = runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "first"}) }()
	testkit.Eventually(t, "a model call", func() bool { return model.Calls() == 1 })

	queued := make(chan host.RunResponse, 1)
	go func() {
		result, _ := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "second"})
		queued <- result
	}()
	testkit.Eventually(t, "two active Runs", func() bool { return runner.ActiveRuns() == 2 })

	// The started Run is the one AbortSession prefers.
	if err := runner.AbortSession(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-queued:
		t.Fatalf("canceling the started run settled the queued one: %+v", result)
	case <-time.After(50 * time.Millisecond):
	}

	// Let the first Run leave before canceling again, so the next
	// AbortSession can only match the queued Run (its handle is the only one
	// registered), settling it as canceled instead of leaving it invisible.
	testkit.Eventually(t, "one active Run", func() bool { return runner.ActiveRuns() == 1 })
	testkit.Eventually(t, "a Run to abort", func() bool { return runner.AbortSession(ctx, s.ID) == nil })
	select {
	case result := <-queued:
		if result.Result.Status != core.RunStatusCanceled {
			t.Fatalf("queued status = %q err=%v, want canceled", result.Result.Status, result.Result.Error)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("queued run was not canceled")
	}
	close(block)
}

func TestSessionMutationsRespectTheLock(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	model := testkit.NewFakeModel(testkit.Text("slow"))
	model.Block = block
	runner, _ := newRunner(t, profile.AgentProfile{Name: "slow", Model: model, Tools: []models.Tool{testkit.DemoEchoTool()}})
	ctx := context.Background()
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "slow"})

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "first"})
	}()
	// Calls() > 0 means the Run holds the Session lock and is talking to the Model.
	testkit.Eventually(t, "a model call", func() bool { return model.Calls() == 1 })

	if _, err := runner.SetToolActive(ctx, s.ID, testkit.DemoToolID, false); !models.IsCode(err, models.CodeBusy) {
		t.Fatalf("SetToolActive during a run err = %v, want busy", err)
	}
	if err := runner.DeleteSession(ctx, s.ID); !models.IsCode(err, models.CodeBusy) {
		t.Fatalf("DeleteSession during a run err = %v, want busy", err)
	}
	close(block)
	<-done
	if _, err := runner.SetToolActive(ctx, s.ID, testkit.DemoToolID, false); err != nil {
		t.Fatalf("SetToolActive after the run: %v", err)
	}
	entry, err := runner.SetToolActive(ctx, s.ID, testkit.DemoToolID, true)
	if err != nil || !entry.Active {
		t.Fatalf("reactivate: %+v err=%v", entry, err)
	}
}

// blockingGetStore stalls Get until its context ends, standing in for a slow
// or hung Store during the pre-lock load.
type blockingGetStore struct {
	testkit.StoreParts

	once    sync.Once
	started chan struct{}
}

func (s *blockingGetStore) Load(ctx context.Context, _ string) (record.Loaded, error) {
	s.once.Do(func() { close(s.started) })
	<-ctx.Done()
	return record.Loaded{}, ctx.Err()
}

// A Run that is admitted but still loading its Session must be reachable by
// AbortSession; before the handle was registered up front it was invisible.
func TestAbortSessionReachesRunLoadingSession(t *testing.T) {
	t.Parallel()
	blocking := &blockingGetStore{StoreParts: testkit.PartsOf(testkit.MemStore()), started: make(chan struct{})}
	runner, err := host.New(host.Config{
		Store:    testkit.AsStore(blocking),
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}, ModelName: "echo"}), DefaultAgent: "echo",
	})
	if err != nil {
		t.Fatal(err)
	}

	// The Session exists: the store lets an abort of a Run on it in, at
	// whatever stage the Run is.
	if _, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "echo", ID: "loading-1"}); err != nil {
		t.Fatal(err)
	}
	resultCh := make(chan error, 1)
	go func() {
		_, runErr := runner.Run(context.Background(), host.RunRequest{SessionID: "loading-1", Prompt: "hi"})
		resultCh <- runErr
	}()
	<-blocking.started

	if err := runner.AbortSession(context.Background(), "loading-1"); err != nil {
		t.Fatalf("AbortSession while loading = %v", err)
	}
	select {
	case runErr := <-resultCh:
		if !errors.Is(runErr, context.Canceled) {
			t.Fatalf("run error = %v", runErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after AbortSession")
	}
}

// A negative limit is a mistake in the Config, for runs as it is for Sessions.
func TestNewRefusesANegativeMaxActiveRuns(t *testing.T) {
	t.Parallel()
	_, err := host.New(host.Config{Store: testkit.MemStore(), Profiles: registry(t, profile.AgentProfile{Name: "a", Model: testkit.EchoModel{}}), DefaultAgent: "a", Admitter: host.Limits{MaxActiveRuns: -1}})
	if err == nil {
		t.Fatal("New accepted MaxActiveRuns -1")
	}
}
