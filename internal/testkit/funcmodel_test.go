package testkit_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func TestFuncModelAnswersFromTheRequest(t *testing.T) {
	echo, err := models.NewFuncTool("echo", "echo", func(_ context.Context, in struct {
		Text string `json:"text"`
	}) (string, error) {
		return "echoed " + in.Text, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	model := testkit.NewFuncModel(func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		if results := testkit.ToolResults(req); len(results) > 0 {
			return testkit.Text("saw " + results[len(results)-1]), nil
		}
		if strings.Contains(testkit.UserText(req), "please echo") {
			return testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: "echo", Arguments: []byte(`{"text":"hi"}`)}), nil
		}
		return testkit.Text("nothing to do"), nil
	})
	agent, err := core.NewSession(context.Background(), core.WithModel(model), core.WithTools(echo))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	result, err := agent.Prompt(context.Background(), models.UserMessage("please echo"))
	if err != nil {
		t.Fatal(err)
	}
	if got := models.TextOf(*result.FinalMessage); !strings.Contains(got, "echoed hi") {
		t.Fatalf("final = %q", got)
	}
	if model.Calls() != 2 || len(model.Requests()) != 2 {
		t.Fatalf("calls = %d", model.Calls())
	}
}

func TestFuncModelErrorsAndCancellation(t *testing.T) {
	boom := errors.New("provider down")
	failing := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) { return nil, boom })
	if _, err := failing.Stream(context.Background(), models.ModelRequest{}); !errors.Is(err, boom) {
		t.Fatalf("error = %v", err)
	}
	gate := make(chan struct{})
	blocking := testkit.NewFuncModel(func(ctx context.Context, _ models.ModelRequest) (testkit.Script, error) {
		select {
		case <-gate:
			return testkit.Text("released"), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := blocking.Stream(ctx, models.ModelRequest{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled call = %v", err)
	}
}

func TestFuncModelGetsAnIsolatedRequest(t *testing.T) {
	model := testkit.NewFuncModel(func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		req.Messages[0].Parts[0].Text = "mutated"
		return testkit.Text("ok"), nil
	})
	req := models.ModelRequest{Messages: []models.Message{models.UserMessage("original")}}
	if _, err := model.Stream(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if got := models.TextOf(model.Requests()[0].Messages[0]); got != "original" {
		t.Fatalf("recorded request mutated to %q", got)
	}
}
