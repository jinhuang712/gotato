package compaction_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// A Trigger that is due without a reason is a failed part.
func TestATriggerDueWithoutAReasonIsDropped(t *testing.T) {
	t.Parallel()
	rec := conversation(t)
	c := compaction.Compactor{Trigger: triggerFunc(func(compaction.TurnState) (core.CompactionWhy, bool) { return "", true })}
	result, _, err := runOnce(t, rec, compaction.AutoCompact(rec, c))
	if err != nil || result.Status != core.RunStatusCompleted || len(rec.Segments()) != 0 {
		t.Fatalf("result = %+v, err = %v, %d Segments", result, err, len(rec.Segments()))
	}
}

// A Trigger of the user's decides when, and the frame does the rest: here a
// compaction is due at the third Turn of a Session whatever its size, and the
// Event carries the reason the Trigger gave.
func TestACustomTriggerDecidesWhen(t *testing.T) {
	t.Parallel()
	rec := conversation(t)
	var seen []compaction.TurnState
	c := compaction.Compactor{Trigger: triggerFunc(func(state compaction.TurnState) (core.CompactionWhy, bool) {
		seen = append(seen, state)
		return core.CompactionWhyBeforeCacheExpires, true
	})}
	result, model, err := runOnce(t, rec, compaction.AutoCompact(rec, c))
	if err != nil || result.Status != core.RunStatusCompleted || model.Calls() != 1 {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if len(seen) == 0 || seen[0].Turn != 1 || seen[0].Tokens <= 0 || seen[0].Overflow {
		t.Fatalf("the Trigger saw %+v", seen)
	}
	if len(rec.Segments()) != 1 {
		t.Fatalf("%d Segments, want the one the Trigger asked for", len(rec.Segments()))
	}
	var why core.CompactionWhy
	for _, event := range rec.Events() {
		if started, ok := event.(core.CompactionStarted); ok {
			why = started.Why
		}
	}
	if why != core.CompactionWhyBeforeCacheExpires {
		t.Fatalf("the compaction ran for %q", why)
	}
}

// Whatever a Trigger says, a Turn compacts at most once.
func TestATurnCompactsAtMostOnceWhateverTheTriggerSays(t *testing.T) {
	t.Parallel()
	rec := conversation(t)
	auto := compaction.AutoCompact(rec, compaction.Compactor{Trigger: triggerFunc(func(compaction.TurnState) (core.CompactionWhy, bool) { return core.CompactionWhyPastCeiling, true })})
	pending := core.PendingTurn{RunID: "r9", Turn: 1}
	first, err := auto.PrepareTurn(context.Background(), pending)
	if err != nil || !first.Changed {
		t.Fatalf("first = %+v, %v", first, err)
	}
	second, err := auto.PrepareTurn(context.Background(), pending)
	if err != nil || second.Changed || len(rec.Segments()) != 1 {
		t.Fatalf("a second preparation of the Turn compacted again: %+v, %v, %d Segments", second, err, len(rec.Segments()))
	}
}

// A user's writer that wraps a ModelRecap passes the Agent's model on through
// WithAgentModel; the Compactor validates it through the same method, so a
// *ModelRecap and a wrapper are treated like a ModelRecap.
func TestRecapWritersGetTheAgentModelThroughTheirMethods(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("x"))
	plain := compaction.ModelRecap{}
	if err := (compaction.Compactor{Recap: plain}).Validate(); !errors.Is(err, compaction.ErrNoRecapModel) {
		t.Fatalf("Validate = %v", err)
	}
	got, ok := plain.WithAgentModel(model).(compaction.ModelRecap)
	if !ok {
		t.Fatalf("WithAgentModel = %T, want compaction.ModelRecap", plain.WithAgentModel(model))
	}
	if got.Model == nil || plain.Model != nil {
		t.Fatalf("WithAgentModel = %+v; the original %+v must stay as it was", got, plain)
	}
	pointer := &compaction.ModelRecap{}
	if got, ok := pointer.WithAgentModel(model).(compaction.ModelRecap); !ok || got.Model == nil || pointer.Model != nil {
		t.Fatalf("a *ModelRecap: %+v, %v", got, ok)
	}
	wrapped := wrapper{inner: compaction.ModelRecap{}}.WithAgentModel(model)
	if err := (compaction.Compactor{Recap: wrapped}).Validate(); err != nil {
		t.Fatalf("a wrapper that passes the model on is refused: %v", err)
	}
	if err := (compaction.Compactor{Recap: compaction.TruncateRecap{}}).Validate(); err != nil {
		t.Fatalf("TruncateRecap: %v", err)
	}
	if err := (compaction.Compactor{}).Validate(); err != nil {
		t.Fatalf("no writer: %v", err)
	}
}

// wrapper is a user's writer around a ModelRecap.
type wrapper struct{ inner compaction.ModelRecap }

func (w wrapper) Name() string { return "wrapped:" + w.inner.Name() }

func (w wrapper) WriteRecap(ctx context.Context, request compaction.RecapRequest) (models.Message, error) {
	return w.inner.WriteRecap(ctx, request)
}

func (w wrapper) WithAgentModel(model models.Model) compaction.RecapWriter {
	return wrapper{inner: w.inner.WithAgentModel(model).(compaction.ModelRecap)}
}

func (w wrapper) Validate() error { return w.inner.Validate() }

// A Trigger that failed is not asked again in its Turn, also when the bytes
// then made a compaction due that found nothing to close.
func TestATriggerThatFailedIsAskedOncePerTurn(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.commit(models.Message{RunID: "r1", Role: models.RoleUser,
		Parts: []models.ContentPart{{Kind: models.ContentKindImage, MIMEType: "image/png", Data: make([]byte, 600_000)}}}, 1)
	asked := 0
	broken := triggerFunc(func(compaction.TurnState) (core.CompactionWhy, bool) { asked++; panic("no trigger") })
	auto := compaction.AutoCompact(f.rec, compaction.Compactor{Trigger: broken, MaxTranscriptBytes: 1 << 20})
	for _, overflow := range []bool{false, true} {
		if prepared, err := auto.PrepareTurn(f.ctx, core.PendingTurn{RunID: "r1", Turn: 1, Overflow: overflow}); err != nil || prepared.Changed {
			t.Fatalf("prepare = %+v, %v, want nothing to close", prepared, err)
		}
	}
	if asked != 1 {
		t.Errorf("the Trigger was asked %d times in one Turn, want once", asked)
	}
	if _, err := auto.PrepareTurn(f.ctx, core.PendingTurn{RunID: "r1", Turn: 2}); err != nil || asked != 2 {
		t.Errorf("the next Turn asked the Trigger %d times in all, want 2 (%v)", asked, err)
	}
}

// A Trigger of the user's is told the size of the Context with no ceiling,
// the same size it is told with one.
func TestACustomTriggerIsToldTheSizeWithNoCeiling(t *testing.T) {
	t.Parallel()
	rec := conversation(t)
	told := func(policy compaction.CompactPolicy) compaction.TurnState {
		var seen compaction.TurnState
		auto := compaction.AutoCompact(rec, compaction.Compactor{CompactPolicy: policy, Trigger: triggerFunc(func(state compaction.TurnState) (core.CompactionWhy, bool) {
			seen = state
			return "", false
		})})
		if _, err := auto.PrepareTurn(context.Background(), core.PendingTurn{RunID: "r1", Turn: 2}); err != nil {
			t.Fatal(err)
		}
		return seen
	}
	none, ceiling := told(compaction.CompactPolicy{}), told(compaction.CompactPolicy{CeilingTokens: 1 << 30})
	if none.CeilingTokens != 0 || none.Tokens <= 0 || none.Tokens != ceiling.Tokens {
		t.Fatalf("with no ceiling the Trigger saw %+v; with one %+v", none, ceiling)
	}
}
