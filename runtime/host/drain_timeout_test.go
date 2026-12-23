package host_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// A tool that ignores its context holds a Run, and Drain after its ctx ended
// waits for the Run only a bounded time.
func TestDrainReturnsAfterItsContextEvenForAToolThatIgnoresIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	stuck := make(chan struct{})
	started := make(chan struct{})
	tool, err := models.NewFuncTool("stuck", "ignores its context", func(context.Context, struct{}) (string, error) {
		close(started)
		<-stuck
		return "late", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	model := testkit.NewFakeModel(testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: "stuck", Arguments: []byte(`{}`)}), testkit.Text("ok"))
	a, err := host.New(host.Config{
		Store: memStore(), Heartbeat: steadyLiveness,
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: model, Tools: []models.Tool{tool}}), DefaultAgent: "echo",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { close(stuck); _ = a.Close(ctx) })
	a.SetDrainStopWait(300 * time.Millisecond)
	go func() { _, _ = a.Run(ctx, host.RunRequest{Prompt: "go"}) }()
	<-started

	drainCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	began := time.Now()
	err = a.Drain(drainCtx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Drain = %v, want its context's error", err)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Fatalf("Drain took %v after its context ended; a tool that ignores its context must not hold it", took)
	}
}

// Drain has a bound of its own: a Run still going when Config.DrainTimeout is
// over is stopped, with a ctx that has no deadline.
func TestDrainHasATimeoutOfItsOwn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := testkit.NewFakeModel(testkit.Text("slow"))
	block := make(chan struct{})
	model.Block = block
	t.Cleanup(func() { close(block) })
	a, err := host.New(host.Config{
		Store: memStore(), Heartbeat: steadyLiveness, DrainTimeout: 200 * time.Millisecond,
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: model}), DefaultAgent: "echo",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(ctx) })
	result := make(chan host.RunResponse, 1)
	go func() {
		response, _ := a.Run(ctx, host.RunRequest{Prompt: "go"})
		result <- response
	}()
	deadline := time.Now().Add(10 * time.Second)
	for model.Calls() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the Run did not reach the model")
		}
		time.Sleep(5 * time.Millisecond)
	}
	began := time.Now()
	err = a.Drain(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Drain = %v, want the timeout", err)
	}
	if took := time.Since(began); took < 150*time.Millisecond || took > 5*time.Second {
		t.Fatalf("Drain took %v, want about its 200ms timeout", took)
	}
	if response := <-result; response.Reconnect == nil {
		t.Fatalf("the Run the drain stopped = %+v, want a reconnect", response)
	}
}

func TestDrainTimeoutDefaultsToTenSeconds(t *testing.T) {
	t.Parallel()
	if host.DefaultDrainTimeout != 10*time.Second {
		t.Fatalf("DefaultDrainTimeout = %v, want 10s", host.DefaultDrainTimeout)
	}
}

// stubbornModel blocks in Stream until released, whatever its context says.
type stubbornModel struct {
	started chan struct{}
	release chan struct{}
}

func (m *stubbornModel) Stream(context.Context, models.ModelRequest) (models.ModelStream, error) {
	close(m.started)
	<-m.release
	return testkit.NewFakeModel(testkit.Text("late")).Stream(context.Background(), models.ModelRequest{})
}

// Config states nothing: no window, no retention, no sampling.
func (m *stubbornModel) Config() models.ModelConfig { return models.ModelConfig{} }

// A model call that ignores its context keeps the Run going after Drain
// stopped it; Drain still returns after the stop wait.
func TestDrainReturnsAfterTheStopWaitForAModelThatIgnoresItsContext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := &stubbornModel{started: make(chan struct{}), release: make(chan struct{})}
	a, err := host.New(host.Config{
		Store: memStore(), Heartbeat: steadyLiveness,
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: model}), DefaultAgent: "echo",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { close(model.release); _ = a.Close(ctx) })
	a.SetDrainStopWait(300 * time.Millisecond)
	go func() { _, _ = a.Run(ctx, host.RunRequest{Prompt: "go"}) }()
	<-model.started

	drainCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.Drain(drainCtx) }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Drain = %v, want its context's error", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Drain is held by a model call that ignores its context")
	}
}
