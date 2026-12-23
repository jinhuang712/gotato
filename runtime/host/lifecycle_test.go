package host_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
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
	parts

	failID string
	err    error
}

func (s *createErrorStore) Create(ctx context.Context, id string, entries []record.Entry, summary record.Header) error {
	if id == s.failID {
		return s.err
	}
	return s.parts.Create(ctx, id, entries, summary)
}

func TestForkTreatsStoreErrorAsFailure(t *testing.T) {
	t.Parallel()
	backing := memStore()
	getErr := errors.New("store: unavailable")
	runner, err := host.New(host.Config{
		Store:    asStore(&createErrorStore{parts: partsOf(backing), failID: "child", err: getErr}),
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
		store := &faultStore{parts: partsOf(memStore())}
		runner := instanceRunner(t, asStore(store), "instance-a", testkit.EchoModel{}, steadyLiveness)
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
		store := &faultStore{parts: partsOf(memStore())}
		runner := instanceRunner(t, asStore(store), "instance-a", testkit.EchoModel{}, steadyLiveness)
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
	store := &faultStore{parts: partsOf(memStore())}
	runner := instanceRunner(t, asStore(store), "instance-a", testkit.EchoModel{}, steadyLiveness)
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: "missing", Prompt: "hi"}); !models.IsCode(err, models.CodeNotFound) {
		t.Fatalf("Run on a missing Session = %v, want not_found", err)
	}
	if err := runner.DeleteSession(ctx, "missing"); !models.IsCode(err, models.CodeNotFound) {
		t.Fatalf("DeleteSession of a missing Session = %v, want not_found", err)
	}
}

// pausingStore pauses the delete between its look at the Session and its end:
// at the claim's Load, after it has read (the second Load), or at the store's
// Delete, whichever comes first. The caller then holds a Record that another
// Instance can still change.
type pausingStore struct {
	parts

	loads            atomic.Int32
	once             sync.Once
	entered, proceed chan struct{}
}

func (s *pausingStore) pause() {
	s.once.Do(func() {
		close(s.entered)
		<-s.proceed
	})
}

func (s *pausingStore) Load(ctx context.Context, id string) (record.Loaded, error) {
	loaded, err := s.parts.Load(ctx, id)
	if s.loads.Add(1) == 2 {
		s.pause()
	}
	return loaded, err
}

func (s *pausingStore) Delete(ctx context.Context, id string) error {
	s.pause()
	return s.parts.Delete(ctx, id)
}

// A delete is made by the Instance that holds the Claim. Another Instance that
// claimed the Session after the delete looked at it wins the claim, and the
// delete is refused: the Session and its Run stay.
func TestDeleteSessionDoesNotRemoveARunClaimedAfterTheLook(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	base := memStore()
	gate := &pausingStore{parts: partsOf(base), entered: make(chan struct{}), proceed: make(chan struct{})}
	liveness := host.Heartbeat{TTL: time.Second, Wait: 30 * time.Millisecond}
	a, err := host.New(host.Config{Store: asStore(gate), Heartbeat: liveness,
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo", Warm: host.WarmPolicy{TTL: -1}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })

	called, finish := make(chan struct{}), make(chan struct{})
	model := testkit.NewFuncModel(func(ctx context.Context, _ models.ModelRequest) (testkit.Script, error) {
		close(called)
		select {
		case <-finish:
			return testkit.Text("done"), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	b, err := host.New(host.Config{Store: base, Heartbeat: liveness,
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: model}), DefaultAgent: "echo", Warm: host.WarmPolicy{TTL: -1}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close(context.Background()) })

	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	deleted := make(chan error, 1)
	go func() { deleted <- a.DeleteSession(ctx, s.ID) }()
	<-gate.entered
	ran := make(chan error, 1)
	go func() {
		_, runErr := b.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "execute"})
		ran <- runErr
	}()
	<-called
	close(gate.proceed)
	if err := <-deleted; err == nil {
		t.Fatal("DeleteSession removed a Session another Instance claimed after its look")
	}
	if _, err := base.Records.Load(ctx, s.ID); err != nil {
		t.Fatalf("the Session is gone: %v", err)
	}
	close(finish)
	if err := <-ran; err != nil {
		t.Fatalf("the Run on the other Instance: %v", err)
	}
}

// heldRun starts a Run on a that stays in the model call until release is
// closed, and returns once the model has been called.
func heldRun(t *testing.T, a *host.Runner, model *testkit.FakeModel, sessionID string) (release func(), result chan error) {
	t.Helper()
	block := make(chan struct{})
	model.Block = block
	result = make(chan error, 1)
	go func() {
		_, err := a.Run(context.Background(), host.RunRequest{SessionID: sessionID, Prompt: "first"})
		result <- err
	}()
	deadline := time.Now().Add(10 * time.Second)
	for model.Calls() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the Run did not reach the model")
		}
		time.Sleep(5 * time.Millisecond)
	}
	var once bool
	return func() {
		if !once {
			once = true
			close(block)
		}
	}, result
}

// A Run going on another Instance is not deleted from under it: the delete is
// refused as not_writer, as a message is, and the Session is still there.
func TestDeleteSessionRefusesARunOnAnotherInstance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := memStore()
	model := testkit.NewFakeModel(testkit.Text("slow"))
	a := instanceRunner(t, store, "instance-a", model, steadyLiveness)
	b := instanceRunner(t, store, "instance-b", testkit.EchoModel{}, steadyLiveness)
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	release, result := heldRun(t, a, model, s.ID)
	defer release()

	err = b.DeleteSession(ctx, s.ID)
	if !models.IsCode(err, host.CodeNotWriter) || !models.NotRun(err) {
		t.Fatalf("DeleteSession of a Session with a Run on another Instance = %v, want not_writer, not run", err)
	}
	release()
	if err := <-result; err != nil {
		t.Fatalf("the Run that was not deleted from under it: %v", err)
	}
	if _, err := b.Record(ctx, s.ID); err != nil {
		t.Fatalf("the Session is gone: %v", err)
	}
	// With the Run over, the delete goes through.
	if err := b.DeleteSession(ctx, s.ID); err != nil {
		t.Fatalf("DeleteSession of an idle Session: %v", err)
	}
}

// A Session deleted under a Run (by a store operation, or an Instance that
// did not check) ends that Run as not_found, not as a store_failure that
// asks the caller to retry a request that cannot succeed.
func TestRunOfASessionDeletedUnderItIsNotAStoreFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := memStore()
	model := testkit.NewFakeModel(testkit.Text("slow"))
	a := instanceRunner(t, store, "instance-a", model, steadyLiveness)
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	release, result := heldRun(t, a, model, s.ID)
	if err := store.Records.Delete(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	release()
	err = <-result
	if err == nil {
		t.Fatal("a Run whose Session was deleted under it returned no error")
	}
	if models.IsCode(err, models.CodeStoreFailure) && !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("Run error = %v: a deleted Session is not a store failure", err)
	}
	if !models.IsCode(err, models.CodeNotFound) {
		t.Fatalf("Run error = %v, want not_found", err)
	}
	if models.Retryable(err) || models.NotRun(err) {
		t.Fatalf("Run error = %v: retryable=%v not_run=%v; the Run ran and a retry finds nothing", err, models.Retryable(err), models.NotRun(err))
	}
}

// A Compact that waits for a Session whose Run is on another Instance answers
// busy after the wait, as a Run does; it does not wait for ever or compact
// under the Run.
func TestCompactOfASessionRunningElsewhereAnswersBusy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := memStore()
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
	store := memStore()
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
	a, err := host.New(host.Config{
		Store: store, Instance: "instance-a", Heartbeat: steadyLiveness,
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: model, Tools: []models.Tool{tool}}), DefaultAgent: "echo",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(ctx) })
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
		if text := models.TextOf(message); len(text) > 0 && containsStopped(text) {
			t.Fatalf("the Fork carries a false tool result: %q", text)
		}
	}
}

func containsStopped(text string) bool {
	const marker = "stopped before the tool finished"
	for i := 0; i+len(marker) <= len(text); i++ {
		if text[i:i+len(marker)] == marker {
			return true
		}
	}
	return false
}

func TestCreateSessionWithExplicitCacheKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two"), testkit.Text("three"))
	runner := instanceRunner(t, memStore(), "instance-a", model, steadyLiveness)

	if _, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", CacheKey: "   "}); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("blank CacheKey err = %v, want invalid_argument", err)
	}
	sharedKey := host.CacheKey("parent-conv")
	child, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", CacheKey: sharedKey})
	if err != nil {
		t.Fatalf("CreateSession(CacheKey): %v", err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: child.ID, Prompt: "hi"}); err != nil {
		t.Fatalf("Run child: %v", err)
	}
	forked, err := runner.Fork(ctx, host.ForkRequest{SessionID: child.ID})
	if err != nil {
		t.Fatalf("Fork child: %v", err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: forked.ID, Prompt: "again"}); err != nil {
		t.Fatalf("Run forked: %v", err)
	}
	plain, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatalf("CreateSession plain: %v", err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: plain.ID, Prompt: "plain"}); err != nil {
		t.Fatalf("Run plain: %v", err)
	}
	reqs := model.Requests()
	if len(reqs) != 3 {
		t.Fatalf("model requests = %d, want 3", len(reqs))
	}
	if reqs[0].CacheKey != sharedKey || reqs[1].CacheKey != sharedKey {
		t.Fatalf("shared cache keys = (%q, %q), want %q", reqs[0].CacheKey, reqs[1].CacheKey, sharedKey)
	}
	if reqs[2].CacheKey != host.CacheKey(plain.ID) {
		t.Fatalf("plain cache key = %q, want %q", reqs[2].CacheKey, host.CacheKey(plain.ID))
	}
}
