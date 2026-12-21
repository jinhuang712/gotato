package host_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// briefNote is a ContextTransformer that puts a note in front of the history.
type briefNote struct{}

func (briefNote) Transform(_ context.Context, snapshot core.ContextSnapshot) ([]models.Message, error) {
	return append([]models.Message{models.UserMessage("note: answer briefly")}, snapshot.Messages...), nil
}

// TestInspectMatchesTheNextRun checks GOALS.md O9 at the Runner: what
// Inspect reports is what the next Run's first Turn sends, Extensions and
// model options included.
func TestInspectMatchesTheNextRun(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("on its way"))
	maxTokens := models.Sampling{MaxTokens: 256}
	runner, _ := newRunner(t, profile.AgentProfile{
		Name:        "orders",
		Model:       model,
		Instruction: "You track orders.",
		Tools:       []models.Tool{testkit.NewFakeTool("orders.lookup", "shipped")},
		Extensions:  []any{briefNote{}},
		Sampling:    maxTokens,
	})
	ctx := context.Background()
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "orders", Messages: []models.Message{models.UserMessage("where is order 42?")}})
	if err != nil {
		t.Fatal(err)
	}

	report, err := runner.Inspect(ctx, s.ID, host.InspectConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Request.Sampling.MaxTokens != 256 || models.TextOf(report.Request.Messages[0]) != "note: answer briefly" {
		t.Fatalf("the report left out the Spec's Extensions or model options: %+v", report.Request)
	}
	if report.CompactionPending || report.CompactCeilingTokens != 0 {
		t.Fatalf("no compaction is configured: %+v", report)
	}

	var prefix any
	if _, err := runner.StreamRun(ctx, host.RunRequest{SessionID: s.ID, Continue: true}, func(event core.Event) error {
		if built, ok := event.(core.ContextBuilt); ok {
			prefix = built.PrefixHash
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if prefix != report.PrefixHash {
		t.Fatalf("context_built prefix %v, report prefix %s", prefix, report.PrefixHash)
	}
	sent, _ := model.LastRequest()
	want, _ := json.Marshal(report.Request)
	got, _ := json.Marshal(sent)
	if string(got) != string(want) {
		t.Fatalf("the Run sent a different request\n got: %s\nwant: %s", got, want)
	}
}

func TestInspectSaysWhenCompactionIsPending(t *testing.T) {
	t.Parallel()
	runner, _ := newRunner(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}, Compact: compaction.Compactor{CompactPolicy: compaction.CompactPolicy{CeilingTokens: 20000}}})
	ctx := context.Background()
	first, err := runner.Run(ctx, host.RunRequest{Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	report, err := runner.Inspect(ctx, first.SessionID, host.InspectConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if report.CompactionPending || report.CompactCeilingTokens != 20000 {
		t.Fatalf("a short Session is under the ceiling: %+v", report)
	}
	for range 2 {
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: strings.Repeat("word ", 4000)}); err != nil {
			t.Fatal(err)
		}
	}
	report, err = runner.Inspect(ctx, first.SessionID, host.InspectConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if !report.CompactionPending {
		t.Fatalf("a Session past the ceiling must report a pending compaction: approx %d tokens", report.ApproxTokens)
	}
}
