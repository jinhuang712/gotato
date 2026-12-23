package compaction_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// wireOverflowError mirrors *wire.Error: implements ContextOverflow and Public
// without being a *models.RuntimeError.
type wireOverflowError struct{ msg string }

func (e wireOverflowError) Error() string         { return e.msg }
func (e wireOverflowError) Public() string        { return e.msg }
func (e wireOverflowError) ContextOverflow() bool { return true }

// budgetModel refuses any request whose serialized messages exceed maxBytes
// with a wire-style overflow error, and answers smaller requests with a valid Recap.
type budgetModel struct {
	mu       sync.Mutex
	maxBytes int
	maxOut   uint32
	requests []models.ModelRequest
	err      error
}

func (m *budgetModel) Stream(_ context.Context, req models.ModelRequest) (models.ModelStream, error) {
	m.mu.Lock()
	m.requests = append(m.requests, req)
	m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	// Exclude the recap ask message at the end when checking prefix size.
	prefix := req.Messages
	if len(prefix) > 1 {
		prefix = prefix[:len(prefix)-1]
	}
	raw, _ := json.Marshal(prefix)
	if len(raw) > m.maxBytes {
		return nil, wireOverflowError{msg: fmt.Sprintf("model: HTTP 400: prefix %d bytes exceeds true limit %d", len(raw), m.maxBytes)}
	}
	return testkit.NewFakeModel(testkit.Text(goodRecap)).Stream(context.Background(), req)
}

func (m *budgetModel) Config() models.ModelConfig {
	return models.ModelConfig{Sampling: models.Sampling{MaxTokens: m.maxOut}}
}

// On overflow, ModelRecap strips the kept tail, preserves the cached prefix
// byte-for-byte, and caps output MaxTokens to DefaultRecapMaxTokens even when
// the model's own limit is much higher (e.g. 384K).
func TestOverflowRecapStripsTailPreservesPrefixAndCapsMaxTokens(t *testing.T) {
	t.Parallel()
	recapModel := &budgetModel{maxBytes: 1 << 20, maxOut: 384_000}
	l := newLive(t, compaction.Compactor{Recap: compaction.ModelRecap{Model: recapModel}})
	for _, p := range []string{"one", "two", "three"} {
		l.must(testkit.NewFakeModel(answering("reply to "+p)), p)
	}
	model := &stepModel{steps: []any{refusal{}, answering("done")}}
	if result, err := l.run(model, "four", "ok"); err != nil || result.Status != core.RunStatusCompleted {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if len(recapModel.requests) != 1 {
		t.Fatalf("recap calls = %d, want 1", len(recapModel.requests))
	}
	refused := model.requests[0]
	sent := recapModel.requests[0]
	if strings.Contains(models.TextOf(sent.Messages[len(sent.Messages)-1]), "history_tokens=") {
		t.Fatal("overflow recovery requested a budget suggestion")
	}
	if sent.Sampling.MaxTokens != compaction.DefaultRecapMaxTokens {
		t.Errorf("overflow recap MaxTokens = %d, want %d", sent.Sampling.MaxTokens, compaction.DefaultRecapMaxTokens)
	}
	prefixLen := len(sent.Messages) - 1 // drop the recap ask
	if prefixLen <= 0 || prefixLen >= len(refused.Messages) {
		t.Fatalf("prefixLen = %d, refused = %d", prefixLen, len(refused.Messages))
	}
	wantPrefix, _ := json.Marshal(refused.Messages[:prefixLen])
	gotPrefix, _ := json.Marshal(sent.Messages[:prefixLen])
	if !bytes.Equal(gotPrefix, wantPrefix) {
		t.Fatalf("recap prefix diverges from refused request:\n got %s\nwant %s", gotPrefix, wantPrefix)
	}
	if sent.SystemInstructions != refused.SystemInstructions || sent.CacheKey != refused.CacheKey {
		t.Error("system or cache key changed between refused request and overflow recap")
	}
}

// When the provider's true limit is far below the configured ceiling so even
// stripping the kept tail overflows, overflow compaction retreats the cut
// geometrically until a warm Recap fits, closes the remaining pre-tail in safe
// chunks with Recaps, and keeps the original tail verbatim at the end.
func TestOverflowRetreatsGeometricallyAndClosesInChunksWithRecaps(t *testing.T) {
	t.Parallel()
	// Six tool-heavy turns (~1200 bytes of tool output each) before the kept tail.
	// Compaction compresses tool results to short refs, so once chunk 1 closes
	// into Segment 1, the remaining pre-tail fits in subsequent Recap chunks.
	pad := strings.Repeat("log-entry ", 200)
	recapModel := &budgetModel{maxBytes: 7500, maxOut: 384_000}
	l := newLive(t, compaction.Compactor{
		Recap: compaction.ModelRecap{Model: recapModel},
		Cut:   compaction.TailBudget{KeepMessages: 2},
	})
	for i := 1; i <= 6; i++ {
		steps := &stepModel{steps: []any{calling(fmt.Sprintf("r%d", i), 200, 20), answering(fmt.Sprintf("ans-%d", i))}}
		if _, err := l.run(steps, fmt.Sprintf("turn-%d", i), pad); err != nil {
			t.Fatal(err)
		}
	}
	model := &stepModel{steps: []any{refusal{}, answering("final-ok")}}
	result, err := l.run(model, "final-prompt", "ok")
	if err != nil || result.Status != core.RunStatusCompleted {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	segments := l.writer.Record().Segments()
	if len(segments) < 2 {
		t.Fatalf("segments = %d, want >= 2 chunks from geometric retreat", len(segments))
	}
	for _, seg := range segments {
		if seg.Recap == "" {
			t.Errorf("segment %d missing Recap after geometric retreat", seg.Number)
		}
	}
	// Original kept tail (ans-6 and final-prompt + final-ok) stays intact.
	tailDump := dump(l.writer.Record().Tail())
	if !strings.Contains(tailDump, "ans-6") || !strings.Contains(tailDump, "final-prompt") {
		t.Errorf("kept tail lost recent messages: %s", tailDump)
	}
	// Every CompactionStarted pairs with CompactionEnded.
	started, ended := 0, 0
	for _, e := range l.writer.Record().Events() {
		switch e.(type) {
		case core.CompactionStarted:
			started++
		case core.CompactionEnded:
			ended++
		}
	}
	if started != ended || started != len(segments) {
		t.Errorf("started=%d ended=%d segments=%d; want all equal", started, ended, len(segments))
	}
}

// When retreating reaches the very first Turn and even that overflows,
// overflow compaction falls back cleanly to a mechanical Segment carrying the
// provider's overflow error text and still keeps the tail intact.
func TestOverflowFallsBackToMechanicalWhenNoEarlierTurnFits(t *testing.T) {
	t.Parallel()
	recapModel := &budgetModel{maxBytes: 1} // refuses everything as overflow
	l := newLive(t, compaction.Compactor{
		Recap: compaction.ModelRecap{Model: recapModel},
		Cut:   compaction.TailBudget{KeepMessages: 2},
	})
	for _, p := range []string{"one", "two", "three"} {
		l.must(testkit.NewFakeModel(answering("reply to "+p)), p)
	}
	model := &stepModel{steps: []any{refusal{}, answering("done")}}
	if result, err := l.run(model, "four", "ok"); err != nil || result.Status != core.RunStatusCompleted {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	last, runs := l.auto.Last()
	if runs != 1 || last.Compaction == nil {
		t.Fatalf("runs = %d, last = %+v", runs, last)
	}
	if last.Compaction.Recap != "none" || last.Compaction.RecapError != string(models.CodeContextOverflow) {
		t.Errorf("Recap = %q, RecapError = %q; want none / context_overflow", last.Compaction.Recap, last.Compaction.RecapError)
	}
	if !strings.Contains(last.Compaction.RecapErrorText, "exceeds true limit") {
		t.Errorf("RecapErrorText = %q, want provider overflow error", last.Compaction.RecapErrorText)
	}
	if len(recapModel.requests) < 2 {
		t.Errorf("recap attempts = %d, want geometric retreat before mechanical fallback", len(recapModel.requests))
	}
}

// A non-overflow Recap failure (e.g. provider 500) during overflow compaction
// does not retreat; it closes mechanically with that error in one call.
func TestOverflowDoesNotRetreatOnNonOverflowRecapError(t *testing.T) {
	t.Parallel()
	err500 := models.ErrorOf(models.CodeModelFailure, "HTTP 500: upstream down")
	recapModel := &budgetModel{err: err500}
	l := newLive(t, compaction.Compactor{
		Recap: compaction.ModelRecap{Model: recapModel},
		Cut:   compaction.TailBudget{KeepMessages: 2},
	})
	for _, p := range []string{"one", "two", "three"} {
		l.must(testkit.NewFakeModel(answering("reply to "+p)), p)
	}
	model := &stepModel{steps: []any{refusal{}, answering("done")}}
	if result, err := l.run(model, "four", "ok"); err != nil || result.Status != core.RunStatusCompleted {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if len(recapModel.requests) != 1 {
		t.Fatalf("recap calls = %d, want 1 (no retreat on 500)", len(recapModel.requests))
	}
	last, _ := l.auto.Last()
	if last.Compaction.RecapError != string(models.CodeModelFailure) || last.Compaction.RecapErrorText != err500.Message {
		t.Errorf("RecapError=%q RecapErrorText=%q", last.Compaction.RecapError, last.Compaction.RecapErrorText)
	}
}

// Geometric retreat never splits an assistant tool call from its tool results.
func TestOverflowRetreatKeepsToolCallsPairedWithResults(t *testing.T) {
	t.Parallel()
	pad := strings.Repeat("output ", 250)
	recapModel := &budgetModel{maxBytes: 2500, maxOut: 384_000}
	l := newLive(t, compaction.Compactor{
		Recap: compaction.ModelRecap{Model: recapModel},
		Cut:   compaction.TailBudget{KeepMessages: 2},
	})
	for i := 1; i <= 4; i++ {
		steps := &stepModel{steps: []any{calling(strconv.Itoa(i), 200, 20), answering(fmt.Sprintf("done-%d", i))}}
		if _, err := l.run(steps, fmt.Sprintf("task-%d", i), pad); err != nil {
			t.Fatal(err)
		}
	}
	model := &stepModel{steps: []any{refusal{}, answering("ok")}}
	if result, err := l.run(model, "final", "ok"); err != nil || result.Status != core.RunStatusCompleted {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	// Every Recap request prefix must never start with or end inside a broken tool call pair.
	for idx, req := range recapModel.requests {
		prefix := req.Messages[:len(req.Messages)-1]
		if len(prefix) > 0 && prefix[0].Role == models.RoleToolResult {
			t.Errorf("recap attempt %d starts with orphan tool_result", idx)
		}
		if len(prefix) > 0 && prefix[len(prefix)-1].Role == models.RoleAssistant && len(prefix[len(prefix)-1].ToolCalls) > 0 {
			t.Errorf("recap attempt %d ends with unpaired assistant tool_calls", idx)
		}
	}
}
