package compaction_test

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// failedOf is the compaction_failed Event among events, which holds one.
func failedOf(t *testing.T, events []core.Event) core.CompactionFailed {
	t.Helper()
	for _, event := range events {
		if failed, ok := event.(core.CompactionFailed); ok {
			return failed
		}
	}
	t.Fatalf("no compaction_failed among %d Events", len(events))
	return core.CompactionFailed{}
}

// A compaction that fails says what the provider answered beside its code, so
// a log tells why without a second run; one canceled says nothing more than
// its code.
func TestAFailedCompactionSaysWhatTheProviderAnswered(t *testing.T) {
	refused := models.ErrorOf(models.CodeModelFailure, "HTTP 400: Request is missing x-opencode-session")
	model := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) { return nil, refused })
	f := segmentsFixture(t, 4, numberedRecap{})
	before := len(f.rec.Events())
	if result, err := mergeOldest(f.ctx, f.rec, mergeConfig{BudgetTokens: 1, Recap: compaction.ModelRecap{Model: model}}); err != nil || result.Merged {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if failed := failedOf(t, f.rec.Events()[before:]); failed.Cause != models.CodeModelFailure || failed.Error != refused.Message {
		t.Errorf("compaction_failed has cause %q and error %q, want %q", failed.Cause, failed.Error, refused.Message)
	}

	f = segmentsFixture(t, 4, numberedRecap{})
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	before = len(f.rec.Events())
	if _, err := mergeOldest(ctx, f.rec, mergeConfig{BudgetTokens: 1, Recap: compaction.ModelRecap{Model: errModel{ctx.Err()}}}); err == nil {
		t.Fatal("a canceled merge returned no error")
	}
	if failed := failedOf(t, f.rec.Events()[before:]); failed.Cause != models.CodeCanceled || failed.Error != "" {
		t.Errorf("a canceled compaction has cause %q and error %q", failed.Cause, failed.Error)
	}
}
