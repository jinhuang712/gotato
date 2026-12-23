package host_test

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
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
	if !bytes.Equal(got, want) {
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

// countedEcho counts every request as twice its size, as a provider with a
// dense tokenizer does, and has a window.
type countedEcho struct{ windowedEcho }

func (m countedEcho) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	size := 0
	for _, message := range request.Messages {
		size += len(models.TextOf(message))
	}
	reply := testkit.Text("noted")
	reply[len(reply)-1].Usage = models.Usage{InputTokens: uint64(size / 2), OutputTokens: 1}
	return testkit.NewFakeModel(reply).Stream(ctx, request)
}

// The segment budget of an inspection follows the policy in force and the rate
// the provider counts at, stands in the unit of the segment parts, and is not
// what a Recap once suggested.
func TestInspectGivesTheSegmentBudgetInForce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := memStore()
	counted := func(window int) *host.Runner {
		return newRunnerOn(t, st, profile.AgentProfile{Name: "echo", Model: countedEcho{windowedEcho{window: window}}}, noWarm)
	}
	inspect := func(runner *host.Runner, id string) (budget, segments, count int) {
		t.Helper()
		report, err := runner.Inspect(ctx, id, host.InspectConfig{})
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range report.Parts {
			if part.Kind == core.ContextPartKindSegment {
				segments, count = segments+part.Tokens, count+1
			}
		}
		return report.SegmentBudgetTokens, segments, count
	}
	runner := counted(400_000)
	first, err := runner.Run(ctx, host.RunRequest{Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	id := first.SessionID
	fresh, segments, _ := inspect(runner, id)
	if fresh == 0 || segments != 0 {
		t.Fatalf("budget %d beside %d Segment tokens, want a budget and no Segment", fresh, segments)
	}
	for range 4 {
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: strings.Repeat("word ", 4000)}); err != nil {
			t.Fatal(err)
		}
	}
	dense, _, _ := inspect(runner, id)
	if dense < fresh*45/100 || dense > fresh*55/100 {
		t.Errorf("budget at twice the estimate = %d, want about half of %d", dense, fresh)
	}
	if small, _, _ := inspect(counted(100_000), id); small >= dense {
		t.Errorf("budget under a smaller window = %d, want less than %d", small, dense)
	}

	// Segments past a fixed budget are merged; the budget stays what it was.
	fixed := newRunnerOn(t, st, profile.AgentProfile{
		Name: "echo", Model: countedEcho{windowedEcho{window: 400_000}},
		Compact: compaction.Compactor{CompactPolicy: compaction.CompactPolicy{SegmentBudgetTokens: 2000}},
	}, noWarm)
	for range 8 {
		if _, err := fixed.Compact(ctx, id, compaction.CompactConfig{KeepMessages: 1}); err != nil {
			t.Fatal(err)
		}
		if _, err := fixed.Run(ctx, host.RunRequest{SessionID: id, Prompt: strings.Repeat("more ", 4000)}); err != nil {
			t.Fatal(err)
		}
	}
	rec, err := store.View(ctx, st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(rec.Segments(), func(s core.Segment) bool { return len(s.Numbers()) > 1 }) {
		t.Fatalf("no Segment was merged in %d", len(rec.Segments()))
	}
	budget, segments, count := inspect(fixed, id)
	if budget < 900 || budget > 1100 || count == 0 || segments > budget {
		t.Errorf("after a merge %d Segments hold %d tokens beside a budget of %d, want at most about 1000", count, segments, budget)
	}
}
