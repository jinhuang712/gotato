package testkit_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func TestFakeModelRepeatsLastScriptAndRecordsRequests(t *testing.T) {
	model := testkit.NewFakeModel(testkit.Text("a"), testkit.Text("b"))
	agent, err := core.NewSession(context.Background(), core.WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	for i, want := range []string{"a", "b", "b"} {
		result, err := agent.Prompt(context.Background(), models.UserMessage("q"))
		if err != nil || models.TextOf(*result.FinalMessage) != want {
			t.Fatalf("call %d = %v %v", i, result.FinalMessage, err)
		}
	}
	if model.Calls() != 3 || len(model.Requests()) != 3 {
		t.Fatalf("calls = %d", model.Calls())
	}
}

func TestReplayModelFailsWhenExhausted(t *testing.T) {
	model := testkit.NewReplayModel(testkit.Text("only"))
	agent, err := core.NewSession(context.Background(), core.WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	if _, err := agent.Prompt(context.Background(), models.UserMessage("1")); err != nil {
		t.Fatal(err)
	}
	if model.Remaining() != 0 {
		t.Fatalf("remaining = %d", model.Remaining())
	}
	result, err := agent.Prompt(context.Background(), models.UserMessage("2"))
	if result.Status != core.RunStatusFailed || !errors.Is(err, io.ErrUnexpectedEOF) && !models.IsCode(err, models.CodeModelFailure) {
		t.Fatalf("exhausted replay: %+v %v", result, err)
	}
}

func TestReplayModelExposesScriptExhausted(t *testing.T) {
	model := testkit.NewReplayModel()
	if _, err := model.Stream(context.Background(), models.ModelRequest{}); !errors.Is(err, testkit.ErrScriptExhausted) || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("err = %v", err)
	}
}

func TestFakeModelBlockHonorsCancellation(t *testing.T) {
	model := testkit.NewFakeModel(testkit.Text("x"))
	block := make(chan struct{})
	model.Block = block
	stream, err := model.Stream(context.Background(), models.ModelRequest{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := stream.Recv(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocked Recv err = %v", err)
	}
	close(block)
	if _, err := stream.Recv(context.Background()); err != nil {
		t.Fatalf("Recv after unblock: %v", err)
	}
}

func TestFakeModelWithoutScriptsFails(t *testing.T) {
	model := testkit.NewFakeModel()
	if _, err := model.Stream(context.Background(), models.ModelRequest{}); err == nil {
		t.Fatal("FakeModel with no scripts returned a stream")
	}
}

func TestFakeModelRequestsAreIsolated(t *testing.T) {
	model := testkit.NewFakeModel(testkit.Text("a"))
	agent, err := core.NewSession(context.Background(), core.WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	if _, err := agent.Prompt(context.Background(), models.UserMessage("q")); err != nil {
		t.Fatal(err)
	}
	requests := model.Requests()
	if len(requests) == 0 || len(requests[0].Messages) == 0 {
		t.Fatalf("requests = %+v", requests)
	}
	requests[0].Messages[0].Parts[0].Text = "mutated"
	if models.TextOf(model.Requests()[0].Messages[0]) == "mutated" {
		t.Fatal("mutating a returned request reached the recording")
	}
}

// The code under test may change a request after the call; the recording keeps
// what was sent.
func TestAFakeKeepsTheRequestAsItWasSent(t *testing.T) {
	fake := testkit.NewFakeModel(testkit.Text("a"))
	computed := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) {
		return testkit.Text("a"), nil
	})
	for _, model := range []interface {
		models.Model
		Requests() []models.ModelRequest
	}{fake, computed} {
		request := models.ModelRequest{Messages: []models.Message{models.UserMessage("sent")}}
		if _, err := model.Stream(context.Background(), request); err != nil {
			t.Fatal(err)
		}
		request.Messages[0].Parts[0].Text = "changed"
		if got := models.TextOf(model.Requests()[0].Messages[0]); got != "sent" {
			t.Errorf("%T recorded %q", model, got)
		}
	}
}

func TestReplayModelCountsItsRecordedCalls(t *testing.T) {
	model := testkit.NewReplayModel(testkit.Text("hi"))
	if model.Remaining() != 1 {
		t.Fatalf("remaining = %d", model.Remaining())
	}
}

func TestFakeModelDelayWaitsBeforeEachEvent(t *testing.T) {
	model := testkit.NewFakeModel(testkit.Text("x"))
	model.Delay = 30 * time.Millisecond
	stream, err := model.Stream(context.Background(), models.ModelRequest{})
	if err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	if _, err := stream.Recv(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Recv inside the delay: err = %v", err)
	}
	start := time.Now()
	if _, err := stream.Recv(context.Background()); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 20*time.Millisecond {
		t.Fatal("Recv returned before the delay")
	}
}
