package host_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// createErrorStore fails to create one ID, standing in for a Store that is
// broken rather than holding the Session already.
type createErrorStore struct {
	testkit.StoreParts

	failID string
	err    error
}

func (s *createErrorStore) Create(ctx context.Context, id string, entries []record.Entry, summary record.Header) error {
	if id == s.failID {
		return s.err
	}
	return s.StoreParts.Create(ctx, id, entries, summary)
}

func TestForkTreatsStoreErrorAsFailure(t *testing.T) {
	t.Parallel()
	backing := testkit.MemStore()
	getErr := errors.New("store: unavailable")
	runner, err := host.New(host.Config{
		Store:    testkit.AsStore(&createErrorStore{StoreParts: testkit.PartsOf(backing), failID: "child", err: getErr}),
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo",
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	parent, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Fork(ctx, host.ForkRequest{SessionID: parent.ID, NewID: "child"}); !errors.Is(err, getErr) {
		t.Fatalf("fork err = %v, want the store error", err)
	}
	if _, err := store.View(ctx, backing.Records, "child"); !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("fork saved a session despite a store error: %v", err)
	}
}

func TestForkWithExplicitIDIsExclusive(t *testing.T) {
	t.Parallel()
	runner, _ := newRunner(t)
	ctx := context.Background()
	parent, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	const n = 8
	var wg sync.WaitGroup
	results := make(chan error, n)
	for range n {
		wg.Go(func() {
			_, err := runner.Fork(ctx, host.ForkRequest{SessionID: parent.ID, NewID: "shared-fork"})
			results <- err
		})
	}
	wg.Wait()
	close(results)
	succeeded := 0
	for err := range results {
		if err == nil {
			succeeded++
			continue
		}
		// A loser either finds the ID taken or is rejected while the winner
		// holds the lock; neither may overwrite the winner.
		if !errors.Is(err, host.ErrSessionExists) && !models.IsCode(err, models.CodeBusy) {
			t.Fatalf("unexpected fork err = %v", err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("successful forks = %d, want exactly 1", succeeded)
	}
}

// A Fork whose ID is taken reports ErrSessionExists, as CreateSession
// does, and leaves the Session that holds the ID as it was.
func TestForkWithATakenIDIsErrSessionExists(t *testing.T) {
	t.Parallel()
	runner, _ := newRunner(t)
	ctx := context.Background()
	parent, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Fork(ctx, host.ForkRequest{SessionID: parent.ID, NewID: "taken"}); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Fork(ctx, host.ForkRequest{SessionID: parent.ID, NewID: "taken"}); !errors.Is(err, host.ErrSessionExists) {
		t.Fatalf("second Fork = %v, want ErrSessionExists", err)
	}
	if _, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: "taken"}); !errors.Is(err, host.ErrSessionExists) {
		t.Fatalf("CreateSession with a taken ID = %v, want ErrSessionExists", err)
	}
}

// wantNotRunStoreFailure checks that err is a store_failure that says it did
// not run and may be retried, and that the store's raw error is its cause.
func wantNotRunStoreFailure(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s succeeded, want a store failure", what)
	}
	if !models.IsCode(err, models.CodeStoreFailure) {
		t.Fatalf("%s = %v (%T), want code store_failure", what, err, err)
	}
	if !models.NotRun(err) || !models.Retryable(err) {
		t.Fatalf("%s = %v: not_run=%v retryable=%v, want both", what, err, models.NotRun(err), models.Retryable(err))
	}
}

// Every store call a request makes before it writes any step of a Run is
// classified: a raw error of the store is store_failure, marked not run and
// retryable, as the write of a step is store_failure.
func TestStoreErrorsBeforeAnyRunWriteAreClassified(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	newRunner := func(t *testing.T) (*host.Runner, *faultStore, string) {
		t.Helper()
		store := &faultStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
		runner := instanceRunner(t, testkit.AsStore(store), "instance-a", testkit.EchoModel{}, steadyLiveness)
		s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
		if err != nil {
			t.Fatal(err)
		}
		return runner, store, s.ID
	}

	t.Run("Load", func(t *testing.T) {
		runner, store, id := newRunner(t)
		store.fail("Load", true)
		_, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "hi"})
		wantNotRunStoreFailure(t, "Run with Load failing", err)
		store.fail("Load", false)
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "hi"}); err != nil {
			t.Fatalf("the same request after the store returned: %v", err)
		}
	})
	t.Run("Load that times out", func(t *testing.T) {
		runner, store, id := newRunner(t)
		store.err = fmt.Errorf("query: %w", context.DeadlineExceeded)
		store.fail("Load", true)
		response, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "hi"})
		wantNotRunStoreFailure(t, "Run with Load timing out", err)
		if response.SessionID != "" || response.Result.Status != "" {
			t.Fatalf("the response = %+v, want none: the deadline was the store's, not the Run's", response)
		}
	})
	t.Run("StreamSession", func(t *testing.T) {
		runner, store, id := newRunner(t)
		store.fail("Load", true)
		_, err := runner.StreamSession(ctx, id, host.StreamFrom{})
		wantNotRunStoreFailure(t, "StreamSession with Load failing", err)
	})
	t.Run("Create by Run", func(t *testing.T) {
		runner, store, _ := newRunner(t)
		store.fail("Create", true)
		_, err := runner.Run(ctx, host.RunRequest{Prompt: "hi"})
		wantNotRunStoreFailure(t, "Run that creates, with Create failing", err)
	})
	t.Run("Create", func(t *testing.T) {
		runner, store, _ := newRunner(t)
		store.fail("Create", true)
		_, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
		wantNotRunStoreFailure(t, "CreateSession with Create failing", err)
	})
	t.Run("Beat", func(t *testing.T) {
		store := &faultStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
		runner := instanceRunner(t, testkit.AsStore(store), "instance-a", testkit.EchoModel{}, steadyLiveness)
		store.fail("Beat", true)
		_, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
		wantNotRunStoreFailure(t, "CreateSession with the first Beat failing", err)
		_, err = runner.Run(ctx, host.RunRequest{Prompt: "hi"})
		wantNotRunStoreFailure(t, "Run with the first Beat failing", err)
	})
	t.Run("Delete", func(t *testing.T) {
		runner, store, id := newRunner(t)
		store.fail("Delete", true)
		wantNotRunStoreFailure(t, "DeleteSession with Delete failing", runner.DeleteSession(ctx, id))
	})
	t.Run("Fork", func(t *testing.T) {
		runner, store, id := newRunner(t)
		store.fail("Log", true)
		_, err := runner.Fork(ctx, host.ForkRequest{SessionID: id})
		wantNotRunStoreFailure(t, "Fork with the read failing", err)
	})
	t.Run("Record", func(t *testing.T) {
		runner, store, id := newRunner(t)
		store.fail("Log", true)
		_, err := runner.Record(ctx, id)
		wantNotRunStoreFailure(t, "Record with the read failing", err)
		_, err = runner.Events(ctx, id)
		wantNotRunStoreFailure(t, "Events with the read failing", err)
	})
}

// A missing Session stays not_found: the store's own answer is not a failure.
func TestStoreAnswersKeepTheirCode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := &faultStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	runner := instanceRunner(t, testkit.AsStore(store), "instance-a", testkit.EchoModel{}, steadyLiveness)
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: "missing", Prompt: "hi"}); !models.IsCode(err, models.CodeNotFound) {
		t.Fatalf("Run on a missing Session = %v, want not_found", err)
	}
	if err := runner.DeleteSession(ctx, "missing"); !models.IsCode(err, models.CodeNotFound) {
		t.Fatalf("DeleteSession of a missing Session = %v, want not_found", err)
	}
}

// A Compact that waits for a Session whose Run is on another Instance answers
// busy after the wait, as a Run does; it does not wait for ever or compact
// under the Run.
func TestCompactOfASessionRunningElsewhereAnswersBusy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := testkit.MemStore()
	model := testkit.NewFakeModel(testkit.Text("slow"))
	a := instanceRunner(t, store, "instance-a", model, steadyLiveness)
	b := instanceRunner(t, store, "instance-b", testkit.EchoModel{}, host.Heartbeat{TTL: 5 * time.Second, Wait: 200 * time.Millisecond})
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	release, result := heldRun(t, a, model, s.ID)
	defer release()
	_, err = b.Compact(ctx, s.ID, compaction.CompactConfig{})
	if !models.IsCode(err, models.CodeBusy) || !models.NotRun(err) {
		t.Fatalf("Compact of a Session with a Run on another Instance = %v, want busy, not run", err)
	}
	release()
	if err := <-result; err != nil {
		t.Fatalf("the held Run ended with %v", err)
	}
}

// A Fork taken while a Run is going on a live Instance copies what the Record
// holds; it must not carry the tool result "the instance running this tool
// stopped", which is true only of a Record whose writer is gone.
func TestForkMidRunDoesNotCarryAFalseStoppedToolResult(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := testkit.MemStore()
	started := make(chan struct{})
	finish := make(chan struct{})
	tool, err := models.NewFuncTool("slow", "slow tool", func(context.Context, struct{}) (string, error) {
		close(started)
		<-finish
		return "done", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	model := testkit.NewFakeModel(testkit.ToolCalls(models.ToolCall{ID: "call-1", ToolID: "slow", Arguments: []byte(`{}`)}), testkit.Text("ok"))
	a := runnerOf(t, host.Config{
		Store: store, Instance: "instance-a", Heartbeat: steadyLiveness,
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: model, Tools: []models.Tool{tool}}), DefaultAgent: "echo",
	})
	b := instanceRunner(t, store, "instance-b", testkit.EchoModel{}, steadyLiveness)
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := a.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "go"})
		result <- err
	}()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the tool did not start")
	}
	child, err := b.Fork(ctx, host.ForkRequest{SessionID: s.ID})
	if err != nil {
		t.Fatal(err)
	}
	close(finish)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	forked, err := b.Record(ctx, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range forked.Messages {
		if text := models.TextOf(message); strings.Contains(text, "stopped before the tool finished") {
			t.Fatalf("the Fork carries a false tool result: %q", text)
		}
	}
}
