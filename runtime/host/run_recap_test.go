package host_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/internal/testkit"
	itext "github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// roundModel stands for a wire.Client of a recognized Claude or OpenAI
// provider, which is sent only the current Round's reasoning.
type roundModel struct{ *testkit.FakeModel }

func (roundModel) Config() models.ModelConfig {
	return models.ModelConfig{Facts: models.ModelFacts{RoundReasoning: true}}
}

func thinkingReply(text string) testkit.Script {
	return testkit.Script{
		{Kind: models.ModelEventKindReasoningDelta, Text: "plan"},
		{Kind: models.ModelEventKindReasoningDone, ReasoningArtifact: []byte(`{"type":"thinking","signature":"sig"}`)},
		{Kind: models.ModelEventKindTextDelta, Text: text},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
	}
}

func storedReasoning(t *testing.T, st store.Store, id string) int {
	t.Helper()
	s, err := store.Open(context.Background(), st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, message := range s.Messages() {
		for _, part := range message.Parts {
			if part.Kind == models.ContentKindReasoning {
				count++
			}
		}
	}
	return count
}

// The Runner asks the Agent's Model whether its provider is sent only the
// current Round's reasoning, and if so compaction, on demand and automatic,
// leaves the reasoning out of the Messages it keeps. Any other Model keeps it.
func TestCompactionLeavesOutReasoningForAModelSentOnlyTheCurrentRound(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, round := range []bool{false, true} {
		model := func() models.Model {
			fake := testkit.NewFakeModel(thinkingReply("a"))
			if round {
				return roundModel{fake}
			}
			return fake
		}

		runner, store := newRunner(t, profile.AgentProfile{Name: "a", Model: model()})
		first, err := runner.Run(ctx, host.RunRequest{Agent: "a", Prompt: "u1"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "u2"}); err != nil {
			t.Fatal(err)
		}
		result, err := runner.Compact(ctx, first.SessionID, compaction.CompactConfig{KeepMessages: 2})
		if err != nil || !result.Replaced {
			t.Fatalf("round=%v: compact = %+v, %v", round, result, err)
		}
		want := 1
		if round {
			want = 0
		}
		if got := storedReasoning(t, store, first.SessionID); got != want {
			t.Errorf("round=%v: Compact kept %d reasoning Parts, want %d", round, got, want)
		}

		// "b" is "a" with a ceiling of one token, which can never be met.
		policy := compaction.Compactor{WindowTokens: 4000, Cut: compaction.TailBudget{TailTokens: 70}}
		tight := policy
		tight.CeilingTokens = 1
		// Keep post-run idle compaction off so compactPastCeiling cannot
		// compact a second time in the background before storedReasoning runs.
		inRun := func(cfg *host.Config) { cfg.Warm = host.WarmPolicy{NoIdleCompaction: true} }
		sharedModel := model()
		runner, store = newRunnerWith(t, inRun, profile.AgentProfile{Name: "a", Model: sharedModel, Compact: policy}, profile.AgentProfile{Name: "b", Model: sharedModel, Compact: tight})
		first, err = runner.Run(ctx, host.RunRequest{Agent: "a", Prompt: "u1"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "u2"}); err != nil {
			t.Fatal(err)
		}
		third, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Agent: "b", Prompt: "u3"})
		// A ceiling of one token can never be met, so the Run ends after its
		// compaction; the compaction is what this checks. The window of 4000
		// tokens leaves the tail its 70.
		if !models.IsCode(err, models.CodeLimitExceeded) || !third.Compacted {
			t.Fatalf("round=%v: the third Run did not compact first: %+v, %v", round, third, err)
		}
		// The kept tail is u2 and its reply.
		want = 1
		if round {
			want = 0
		}
		if got := storedReasoning(t, store, first.SessionID); got != want {
			t.Errorf("round=%v: AutoCompact kept %d reasoning Parts, want %d", round, got, want)
		}
	}
}

func asks(model *testkit.FuncModel) []models.ModelRequest {
	var out []models.ModelRequest
	for _, request := range model.Requests() {
		if isAsk(request) {
			out = append(out, request)
		}
	}
	return out
}

func runThree(t *testing.T, runner *host.Runner) string {
	t.Helper()
	var id string
	for _, prompt := range []string{"one", "two", "three"} {
		result, err := runner.Run(context.Background(), host.RunRequest{SessionID: id, Prompt: prompt})
		if err != nil {
			t.Fatal(err)
		}
		id = result.SessionID
	}
	return id
}

func TestTheModelsRecapIsOffUnlessTheAgentTurnsItOn(t *testing.T) {
	t.Parallel()
	model := recapModel()
	runner, _ := newRunner(t, profile.AgentProfile{Name: "ops", Model: model, Instruction: "be brief"})
	id := runThree(t, runner)
	result, err := runner.Compact(context.Background(), id, compaction.CompactConfig{})
	if err != nil || !result.Replaced || result.Compaction.Recap != "none" {
		t.Fatalf("compact = %+v, %v", result, err)
	}
	if len(asks(model)) != 0 {
		t.Fatal("the model was asked for a Recap by default")
	}
}

// An Agent turns the model's Recap on, and the request for it is the start of
// the next call's, byte for byte, so the provider has it in its cache.
func TestAnAgentTurnsTheModelsRecapOnAndItAsksOnTheCachedPrefix(t *testing.T) {
	t.Parallel()
	model := recapModel()
	agent := profile.AgentProfile{Name: "ops", Model: model, Instruction: "be brief", Compact: compaction.Compactor{Recap: compaction.ModelRecap{}}}
	runner, st := newRunner(t, agent)
	ctx := context.Background()
	id := runThree(t, runner)
	before, err := runner.Inspect(ctx, id, host.InspectConfig{})
	if err != nil {
		t.Fatal(err)
	}
	result, err := runner.Compact(ctx, id, compaction.CompactConfig{})
	if err != nil || !result.Replaced || result.Compaction.Recap != "model" {
		t.Fatalf("compact = %+v, %v", result, err)
	}
	sent := asks(model)
	if len(sent) != 1 {
		t.Fatalf("asks = %d", len(sent))
	}
	n := result.Compaction.ReplacedMessages
	if len(sent[0].Messages) != n+1 || n >= len(before.Request.Messages) {
		t.Fatalf("the Recap's request holds %d Messages for the %d that close of %d", len(sent[0].Messages), n, len(before.Request.Messages))
	}
	next, prefix := before.Request, sent[0]
	next.Messages, prefix.Messages = next.Messages[:n], prefix.Messages[:n]
	next.CacheBreakpoints[len(next.CacheBreakpoints)-1].Index = n - 1
	prefix.Sampling.MaxTokens = next.Sampling.MaxTokens
	want, _ := json.Marshal(next)
	got, _ := json.Marshal(prefix)
	if !bytes.Equal(want, got) {
		t.Fatalf("the Recap's request is not the start of the next call's:\n got %s\nwant %s", got, want)
	}
	if sent[0].CacheKey == "" || sent[0].CacheKey != before.Request.CacheKey {
		t.Errorf("cache key = %q, want %q", sent[0].CacheKey, before.Request.CacheKey)
	}
	rec, err := store.View(ctx, st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.Segments()[0].Recap; got != strings.TrimSpace(agentRecap) {
		t.Errorf("Segment Recap = %q", got)
	}
	for _, m := range rec.Messages() {
		if strings.Contains(models.TextOf(m), itext.RecapAskPrefix) {
			t.Errorf("the ask was stored: %q", models.TextOf(m))
		}
	}
}

func TestAFailedModelRecapKeepsTheSegmentWithoutOne(t *testing.T) {
	t.Parallel()
	model := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) {
		return testkit.Text("Sure, here you go: nothing."), nil
	})
	runner, _ := newRunner(t, profile.AgentProfile{Name: "ops", Model: model, Compact: compaction.Compactor{Recap: compaction.ModelRecap{}}})
	id := runThree(t, runner)
	result, err := runner.Compact(context.Background(), id, compaction.CompactConfig{})
	if err != nil || !result.Replaced || result.Compaction.Recap != "none" {
		t.Fatalf("compact = %+v, %v", result, err)
	}
}

func TestACompactionPastTheCeilingWritesTheRecapWithTheModelWhenTheAgentAsks(t *testing.T) {
	t.Parallel()
	model := recapModel()
	agent := profile.AgentProfile{Name: "ops", Model: model, Compact: compaction.Compactor{CompactPolicy: compaction.CompactPolicy{CeilingTokens: 20000}, Recap: compaction.ModelRecap{}}}
	runner, st := newRunner(t, agent)
	ctx := context.Background()
	var last host.RunResponse
	for i := 0; i < 8 && !last.Compacted; i++ {
		var err error
		last, err = runner.Run(ctx, host.RunRequest{SessionID: last.SessionID, Prompt: strings.Repeat("word ", 4000)})
		if err != nil {
			t.Fatal(err)
		}
	}
	rec, err := store.View(ctx, st.Records, last.SessionID)
	if err != nil || len(rec.Compactions()) == 0 {
		t.Fatalf("no compaction: %v", err)
	}
	if got := rec.Compactions()[0].Recap; got != "model" || len(asks(model)) == 0 {
		t.Fatalf("recap = %q, asks = %d", got, len(asks(model)))
	}
}
