package compaction_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/store"
)

// reported is a Script that calls tool c<n> and reports usage for its request.
func calling(n string, input, output uint64) testkit.Script {
	script := testkit.ToolCalls(models.ToolCall{ID: models.ToolCallID("c" + n), ToolID: "demo.read", Arguments: []byte(`{}`)})
	script[len(script)-1].Usage = models.Usage{InputTokens: input, OutputTokens: output}
	return script
}

// A Run that reaches the ceiling between two Turns is compacted there and
// goes on: the Segment holds what came before, the latest Turn stays with its
// tool call and result, and another instance builds the same request.
func TestARunPastTheCeilingIsCompactedBetweenTurnsAndGoesOn(t *testing.T) {
	t.Parallel()
	l := newLive(t, compaction.Compactor{CeilingTokens: 5000})
	l.must(testkit.NewFakeModel(answering("earlier answer")), "an earlier question")
	model := &stepModel{steps: []any{calling("1", 400, 10), calling("2", 9000, 1000), answering("all done")}}
	result, err := l.run(model, "investigate", strings.Repeat("log line ", 350))
	if err != nil || result.Status != core.RunStatusCompleted || models.TextOf(*result.FinalMessage) != "all done" {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if model.calls() != 3 || result.Metrics.Turns != 3 {
		t.Fatalf("%d model calls in %d Turns, want 3 and 3", model.calls(), result.Metrics.Turns)
	}
	if got := whyOf(l.writer.Record()); len(got) != 1 || got[0] != core.CompactionWhyPastCeiling {
		t.Fatalf("compactions = %v, want one past_ceiling", got)
	}
	// The two requests before the ceiling were not compacted; the third holds
	// the Segment, and ends with the latest Turn, the call with its result.
	if first := models.TextOf(model.requests[1].Messages[0]); strings.Contains(first, "<segment") {
		t.Fatalf("the second request already holds a Segment: %q", first)
	}
	third := model.requests[2].Messages
	if !strings.Contains(models.TextOf(third[0]), `<segment n="1"`) {
		t.Fatalf("the third request starts with %q, want the Segment", models.TextOf(third[0]))
	}
	n := len(third)
	if third[n-2].Role != models.RoleAssistant || len(third[n-2].ToolCalls) != 1 || third[n-2].ToolCalls[0].ID != "c2" ||
		third[n-1].Role != models.RoleToolResult || third[n-1].ToolResult.CallID != "c2" {
		t.Fatalf("the request does not end with the latest tool call and its result: %s", encode(t, third[n-2:]))
	}
	// The Segment keeps the Run's prompt word for word, and a line per tool call.
	segment := encode(t, l.writer.Record().Segments()[0].Messages)
	if !strings.Contains(segment, "investigate") || !strings.Contains(segment, "demo.read") {
		t.Errorf("the Segment lacks the Run's prompt or its tool call: %s", segment)
	}
	// Another instance loads the Session and builds the request the Run sent.
	if err := l.writer.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	reloaded, err := store.View(context.Background(), l.store, "long")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := encode(t, core.ForModel(reloaded.Messages()[:len(third)])), encode(t, third); got != want {
		t.Fatalf("the reloaded Session builds another request\n got: %s\nwant: %s", got, want)
	}
}

// The provider refuses a request as too long: the Session is compacted and the
// call is sent again, once. The Segments before keep their bytes.
func TestARequestRefusedAsTooLongIsCompactedAndSentAgainOnce(t *testing.T) {
	t.Parallel()
	l := newLive(t, compaction.Compactor{})
	for _, prompt := range []string{"one", "two", "three"} {
		l.must(testkit.NewFakeModel(answering("reply to "+prompt)), prompt)
	}
	if result, err := compaction.Compact(context.Background(), l.writer.Record(), compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 2}); err != nil || !result.Replaced {
		t.Fatalf("compact = %+v, %v", result, err)
	}
	// Two Runs that read a large result each: a Segment keeps a line per call.
	for _, prompt := range []string{"four", "five"} {
		steps := &stepModel{steps: []any{calling(prompt, 300, 10), answering("reply to " + prompt)}}
		if result, err := l.run(steps, prompt, strings.Repeat("log line ", 350)); err != nil || result.Status != core.RunStatusCompleted {
			t.Fatalf("%q: %+v, %v", prompt, result, err)
		}
	}
	segmentOne := encode(t, l.writer.Record().Segments()[0].Messages)

	model := &stepModel{steps: []any{refusal{}, answering("fits now")}}
	result, err := l.run(model, "six", "ok")
	if err != nil || result.Status != core.RunStatusCompleted || model.calls() != 2 {
		t.Fatalf("result = %+v, err = %v, %d calls", result, err, model.calls())
	}
	if got := whyOf(l.writer.Record()); len(got) != 2 || got[1] != core.CompactionWhyOverflow {
		t.Fatalf("compactions = %v, want on_demand then overflow", got)
	}
	refused, sent := model.requests[0].Messages, model.requests[1].Messages
	if compaction.EstimateTokens(sent) >= compaction.EstimateTokens(refused) {
		t.Fatalf("the second request has %d tokens, the refused one %d", compaction.EstimateTokens(sent), compaction.EstimateTokens(refused))
	}
	segments := l.writer.Record().Segments()
	if len(segments) != 2 || encode(t, segments[0].Messages) != segmentOne {
		t.Fatalf("Segment 1 changed, or no Segment 2: %d Segments", len(segments))
	}
	// The request starts with Segment 1's bytes, then Segment 2.
	head, wantHead := encode(t, sent[:len(segments[0].Messages)]), encode(t, core.ForModel(segments[0].Messages))
	if head != wantHead {
		t.Fatalf("the request does not start with Segment 1 as it was\n got: %s\nwant: %s", head, wantHead)
	}
	if last := models.TextOf(sent[len(sent)-1]); last != "six" {
		t.Errorf("the request ends with %q, want the prompt of the Run", last)
	}
}

// A second refusal in the same Turn ends the Run with context_overflow, after
// one compaction and one retry.
func TestASecondRefusalEndsTheRunWithContextOverflow(t *testing.T) {
	t.Parallel()
	l := newLive(t, compaction.Compactor{})
	for _, prompt := range []string{"one", "two", "three"} {
		l.must(testkit.NewFakeModel(answering("reply to "+prompt)), prompt)
	}
	model := &stepModel{steps: []any{refusal{}, refusal{}, answering("never")}}
	result, err := l.run(model, "four", "ok")
	if !models.IsCode(err, models.CodeContextOverflow) || result.Status != core.RunStatusFailed || model.calls() != 2 {
		t.Fatalf("result = %+v, err = %v, %d calls", result, err, model.calls())
	}
	if got := whyOf(l.writer.Record()); len(got) != 1 || got[0] != core.CompactionWhyOverflow {
		t.Fatalf("compactions = %v, want one overflow", got)
	}
}

// A Turn compacts at most once: a refusal after the Turn compacted past the
// ceiling is not compacted again.
func TestATurnThatCompactedPastTheCeilingIsNotCompactedAgainOnAnOverflow(t *testing.T) {
	t.Parallel()
	l := newLive(t, compaction.Compactor{CeilingTokens: 5000})
	l.must(testkit.NewFakeModel(answering("earlier answer")), "an earlier question")
	model := &stepModel{steps: []any{calling("1", 9000, 1000), refusal{}, answering("never")}}
	result, err := l.run(model, "investigate", "ok")
	if !models.IsCode(err, models.CodeContextOverflow) || result.Status != core.RunStatusFailed || model.calls() != 2 {
		t.Fatalf("result = %+v, err = %v, %d calls", result, err, model.calls())
	}
	if got := whyOf(l.writer.Record()); len(got) != 1 || got[0] != core.CompactionWhyPastCeiling {
		t.Fatalf("compactions = %v, want one past_ceiling", got)
	}
}

// Still past the ceiling after the Turn's compaction, the Run ends with
// limit_exceeded and no further call is made. One prompt too large for the
// ceiling is the cause here: a large tool result is spilled, so it is not.
func TestARunStillPastTheCeilingAfterItsCompactionEndsWithLimitExceeded(t *testing.T) {
	t.Parallel()
	l := newLive(t, compaction.Compactor{CeilingTokens: 5000})
	l.must(testkit.NewFakeModel(answering("earlier answer")), "an earlier question")
	model := &stepModel{steps: []any{calling("1", 400, 10), answering("never")}}
	result, err := l.run(model, strings.Repeat("a very large prompt ", 2000), "ok")
	if !models.IsCode(err, models.CodeLimitExceeded) || result.Status != core.RunStatusFailed || model.calls() != 0 {
		t.Fatalf("result = %+v, err = %v, %d calls", result, err, model.calls())
	}
	if !strings.Contains(err.Error(), "past the ceiling") {
		t.Errorf("the error does not say why: %v", err)
	}
	if got := whyOf(l.writer.Record()); len(got) != 1 || got[0] != core.CompactionWhyPastCeiling {
		t.Fatalf("compactions = %v, want one past_ceiling", got)
	}
}

// With no window and no ceiling, past-the-ceiling compaction is off; a window
// gives the default ceiling; a negative ceiling turns it off.
func TestTheCeilingComesFromTheWindowUnlessSet(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		policy compaction.CompactPolicy
		want   int
	}{
		{"no window, no ceiling", compaction.CompactPolicy{}, 0},
		{"a 200K window", compaction.CompactPolicy{WindowTokens: 200_000}, 180_000},
		{"a small window keeps the reserve", compaction.CompactPolicy{WindowTokens: 64_000}, 48_000},
		{"a window too small to leave any", compaction.CompactPolicy{WindowTokens: 10_000}, 0},
		{"the ceiling wins", compaction.CompactPolicy{WindowTokens: 200_000, CeilingTokens: 1234}, 1234},
		{"a negative ceiling is off", compaction.CompactPolicy{WindowTokens: 200_000, CeilingTokens: -1}, 0},
	} {
		if got := compaction.AutoCompact(nil, compaction.Compactor{CompactPolicy: tc.policy}).CeilingTokens(); got != tc.want {
			t.Errorf("%s: ceiling = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// After a compaction the usage of the old replies no longer counts: the kept
// Messages carry none, so the size is estimated afresh.
func TestACompactionClearsTheUsageOfTheMessagesItKeeps(t *testing.T) {
	t.Parallel()
	l := newLive(t, compaction.Compactor{})
	for _, prompt := range []string{"one", "two", "three"} {
		l.must(testkit.NewFakeModel(answering("reply to "+prompt)), prompt)
	}
	if _, err := compaction.Compact(context.Background(), l.writer.Record(), compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 2}); err != nil {
		t.Fatal(err)
	}
	for _, message := range l.writer.Record().Tail() {
		if message.Usage != (models.Usage{}) {
			t.Fatalf("a kept Message still carries usage: %+v", message)
		}
	}
}

func TestReloadedTokenRateSizesTheContextBeforeAndAfterCompaction(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	compactCountedStretch(t, f)
	f.user("next-run", "next", 503)
	reloaded := f.reload()
	request := models.ModelRequest{SystemInstructions: strings.Repeat("x", 8000)}
	const ceiling = 3500
	estimated := func() int {
		_, segments := sizes(reloaded.Segments())
		return segments + compaction.EstimateTokens(reloaded.Tail()) + 2000
	}
	wantTokens := countedTokenRate * estimated()
	var state compaction.TurnState
	auto := compaction.AutoCompact(reloaded, compaction.Compactor{
		CeilingTokens: ceiling, SegmentBudgetTokens: 10000, Cut: compaction.TailBudget{KeepMessages: 1},
		Trigger: triggerFunc(func(next compaction.TurnState) (core.CompactionWhy, bool) {
			state = next
			return (compaction.CeilingTrigger{}).Due(f.ctx, next)
		}),
	})
	if why, due := auto.PendingFor(request); !due || why != core.CompactionWhyPastCeiling {
		t.Fatalf("PendingFor = %q, %v, want past_ceiling, true", why, due)
	}
	if state.Tokens != wantTokens || state.BudgetTokens != 5000 {
		t.Fatalf("PendingFor state = %+v, want %d tokens and a 5000-token budget", state, wantTokens)
	}
	prepared, err := auto.PrepareTurn(f.ctx, core.PendingTurn{RunID: "next-run", Turn: 1, Request: request})
	if state.Tokens != wantTokens {
		t.Errorf("PrepareTurn tokens = %d, want %d", state.Tokens, wantTokens)
	}
	fresh := estimated()
	if fresh >= ceiling {
		t.Fatalf("unscaled estimate after compaction = %d, want less than ceiling %d", fresh, ceiling)
	}
	wantSize := fmt.Sprintf("about %d tokens, ceiling %d", countedTokenRate*fresh, ceiling)
	if !prepared.Changed || !models.IsCode(err, models.CodeLimitExceeded) || !strings.Contains(err.Error(), wantSize) {
		t.Fatalf("PrepareTurn = %+v, %v, want a compaction and limit_exceeded with %q", prepared, err, wantSize)
	}
}

// Without a Run in flight the Record is below the ceiling by its size, and
// PendingFor says so by the same count the Loop uses.
func TestPendingFollowsTheReportedUsage(t *testing.T) {
	t.Parallel()
	l := newLive(t, compaction.Compactor{CeilingTokens: 5000})
	l.must(testkit.NewFakeModel(answering("short")), "hi")
	if _, due := l.auto.PendingFor(models.ModelRequest{}); due {
		t.Fatal("a short Session is pending")
	}
	big := answering("long")
	big[len(big)-1].Usage = models.Usage{InputTokens: 9000, OutputTokens: 1000}
	l.must(testkit.NewFakeModel(big), "again")
	if why, due := l.auto.PendingFor(models.ModelRequest{}); !due || why != core.CompactionWhyPastCeiling {
		t.Fatalf("a Session whose last call reported 10000 tokens is pending %v, why %q", due, why)
	}
}

// A Trigger of the host's own needs no ceiling to be asked, before a model call
// and by an inspection alike.
func TestPendingForAsksATriggerWithNoCeilingInForce(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	threeRuns(f)
	always := triggerFunc(func(compaction.TurnState) (core.CompactionWhy, bool) { return core.CompactionWhyOnDemand, true })
	auto := compaction.AutoCompact(f.rec, compaction.Compactor{Trigger: always})
	if why, due := auto.PendingFor(models.ModelRequest{}); !due || why != core.CompactionWhyOnDemand {
		t.Errorf("PendingFor = %q, %v, want what the Trigger said", why, due)
	}
	if prepared, err := auto.PrepareTurn(f.ctx, core.PendingTurn{RunID: "next", Turn: 1}); err != nil || !prepared.Changed {
		t.Errorf("PrepareTurn = %+v, %v, want a compaction", prepared, err)
	}
}

// The instruction and the tools count toward the size before a model call, so
// a request whose Messages fit the ceiling can still be past it.
func TestPendingForCountsTheInstructionAndTheTools(t *testing.T) {
	t.Parallel()
	l := newLive(t, compaction.Compactor{CeilingTokens: 500})
	l.must(testkit.NewFakeModel(testkit.Text("short")), "hi")
	if _, due := l.auto.PendingFor(models.ModelRequest{}); due {
		t.Fatal("a short Session is pending")
	}
	request := models.ModelRequest{SystemInstructions: strings.Repeat("be careful ", 400)}
	if _, due := l.auto.PendingFor(request); !due {
		t.Fatal("a long instruction does not make the Session pending")
	}
}

// The automatic compaction at the start of a Run closes a Segment, and the
// Run's request holds it.
func TestAutoCompactClosesASegmentAtRunStart(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	big := strings.Repeat("log line ", 400)
	for i := range 10 {
		run := fmt.Sprintf("r%d", i)
		f.user(run, "question "+run, i*3)
		m := models.Message{Role: models.RoleAssistant, RunID: models.RunID(run), StopReason: models.StopReasonToolCalls,
			ToolCalls: []models.ToolCall{{ID: models.ToolCallID("c" + run), ToolID: "logs.read", Arguments: []byte(`{}`)}}}
		f.commit(m, i*3+1)
		f.commit(models.Message{Role: models.RoleToolResult, RunID: models.RunID(run), ToolResult: &models.ToolResult{CallID: models.ToolCallID("c" + run), Status: models.ToolResultStatusOK},
			Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: big}}}, i*3+1)
		f.reply(run, "answer "+run, i*3+2)
	}
	before := compaction.EstimateTokens(f.rec.Messages())
	auto := compaction.AutoCompact(f.rec, compaction.Compactor{CeilingTokens: before / 2})
	model := testkit.NewFakeModel(testkit.Text("ok"))
	agent, err := core.NewSession(context.Background(), core.WithModel(model), core.WithTranscript(f.writer), core.WithExtension(auto))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	if _, err := agent.Prompt(context.Background(), models.UserMessage("next")); err != nil {
		t.Fatal(err)
	}
	last, runs := auto.Last()
	if runs != 1 || !last.Replaced || last.Compaction.Segment != 1 || last.TokensAfter >= before {
		t.Fatalf("auto compaction: %+v (%d)", last, runs)
	}
	request, _ := model.LastRequest()
	if !strings.Contains(models.TextOf(request.Messages[0]), `<segment n="1"`) {
		t.Fatalf("the request does not start with the Segment: %q", models.TextOf(request.Messages[0]))
	}
	if !strings.Contains(request.SystemInstructions, core.TagsSentence) {
		t.Error("the request lacks the sentence about the tags")
	}
	// The latest Run stays as it was, tool call and result together.
	var kept []string
	for _, m := range f.rec.Tail() {
		if m.Role == models.RoleToolResult {
			kept = append(kept, "result")
		}
		if len(m.ToolCalls) > 0 {
			kept = append(kept, "call")
		}
	}
	if !slices.Equal(kept, []string{"call", "result"}) {
		t.Errorf("the kept tail holds %v", kept)
	}
	// Below the ceiling the next Run does nothing.
	if _, err := agent.Prompt(context.Background(), models.UserMessage("again")); err != nil {
		t.Fatal(err)
	}
	if _, runs := auto.Last(); runs != 1 {
		t.Fatalf("compacted again below the ceiling: %d", runs)
	}
}

// A notice or a steer committed after a Turn's tool results comes last in the
// Transcript. A compaction before the next model call keeps the whole Turn the
// model continues: its reply, its tool results, and what followed them.
func TestACompactionMidRunKeepsTheToolResultsBeforeANoticeOrASteer(t *testing.T) {
	t.Parallel()
	for _, interjection := range []string{"none", "notice", "steer"} {
		t.Run(interjection, func(t *testing.T) {
			l := newLive(t, compaction.Compactor{CeilingTokens: 5000})
			l.must(testkit.NewFakeModel(answering(strings.Repeat("earlier answer ", 1000))), "an earlier question")
			var agent *core.Session
			tool := testkit.NewFakeTool("demo.read", "")
			tool.Handler = func(ctx context.Context, use models.ToolUse) (models.ToolResult, error) {
				if use.CallID == "c0" {
					var err error
					switch interjection {
					case "notice":
						_, err = agent.Notice(ctx, "deploy", "the deploy finished")
					case "steer":
						err = agent.Steer(ctx, models.UserMessage("also look at the config"))
					}
					if err != nil {
						t.Errorf("%s: %v", interjection, err)
					}
				}
				return models.ToolResult{Status: models.ToolResultStatusOK, Content: []models.ContentPart{{Kind: models.ContentKindText, Text: strings.Repeat("data ", 200)}}}, nil
			}
			var calls []models.ToolCall
			for i := range 3 {
				calls = append(calls, models.ToolCall{ID: models.ToolCallID(fmt.Sprint("c", i)), ToolID: "demo.read", Arguments: []byte(`{}`)})
			}
			first := testkit.ToolCalls(calls...)
			first[len(first)-1].Usage = models.Usage{InputTokens: 4900, OutputTokens: 50}
			model := &stepModel{steps: []any{first, answering("done")}}
			var err error
			agent, err = core.NewSession(context.Background(), core.WithModel(model), core.WithTranscript(l.writer),
				core.WithTools(tool), core.WithExtension(l.auto))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = agent.Close(context.Background()) }()
			result, err := agent.Prompt(context.Background(), models.UserMessage("check the three files"))
			if err != nil || result.Status != core.RunStatusCompleted || model.calls() != 2 {
				t.Fatalf("result = %+v, err = %v, %d calls", result, err, model.calls())
			}
			if got := whyOf(l.writer.Record()); len(got) != 1 || got[0] != core.CompactionWhyPastCeiling {
				t.Fatalf("compactions = %v, want one past_ceiling", got)
			}
			results := 0
			for _, message := range model.requests[1].Messages {
				if message.Role == models.RoleToolResult {
					results++
				}
			}
			if results != 3 {
				t.Fatalf("the second request holds %d tool results, want 3", results)
			}
		})
	}
}
