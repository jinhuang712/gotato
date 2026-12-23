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
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
)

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
