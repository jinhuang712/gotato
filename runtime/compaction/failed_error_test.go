package compaction_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"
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
	t.Parallel()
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

// TestAClosedSegmentRecordsTheRecapFailure checks public failure text in the result and Record.
func TestAClosedSegmentRecordsTheRecapFailure(t *testing.T) {
	t.Parallel()
	refused := models.ErrorOf(models.CodeModelFailure, "HTTP 400: Request is missing x-opencode-session")
	for _, tc := range []struct {
		name    string
		writer  compaction.RecapWriter
		why     core.CompactionWhy
		build   func(*fixture) func(context.Context) (models.ModelRequest, error)
		code    string
		message string
	}{
		{
			"provider refusal", compaction.ModelRecap{Model: errModel{refused}}, core.CompactionWhyOnDemand,
			func(f *fixture) func(context.Context) (models.ModelRequest, error) { return f.contextOf(nil) }, "model_failure", refused.Message,
		},
		{"context failure", compaction.ModelRecap{Model: errModel{refused}}, core.CompactionWhyOnDemand, func(*fixture) func(context.Context) (models.ModelRequest, error) {
			return func(context.Context) (models.ModelRequest, error) { return models.ModelRequest{}, refused }
		}, "model_failure", refused.Message},
		{"plain error", failingRecap{}, core.CompactionWhyOnDemand, nil, "model_failure", ""},
		{"panic", panickingRecap{}, core.CompactionWhyOnDemand, nil, "extension_failure", compaction.ErrBadPart.Message},
		{"empty recap", emptyRecap{}, core.CompactionWhyOnDemand, nil, "empty_recap", ""},
		{"no context", compaction.ModelRecap{Model: errModel{refused}}, core.CompactionWhyOverflow, nil, "invalid_argument", compaction.ErrNoRecapContext.Message},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			threeRuns(f)
			opts := []compaction.CompactOption{compaction.WithCompactionWhy(tc.why)}
			if tc.build != nil {
				opts = append(opts, compaction.WithRecapContext(tc.build(f)))
			}
			result := mustCompact(t, f.rec, compaction.Compactor{Recap: tc.writer}, compaction.CompactConfig{}, opts...)
			if !result.Replaced || len(f.rec.Segments()) != 1 || f.rec.Segments()[0].Recap != "" {
				t.Fatalf("compaction did not close a Segment without a Recap: %+v", result)
			}
			check := func(source string, c *core.Compaction) {
				t.Helper()
				if c == nil || c.Recap != "none" || c.RecapError != tc.code || c.RecapErrorText != tc.message {
					t.Errorf("%s compaction = %+v, want missing Recap with code %q and text %q", source, c, tc.code, tc.message)
				}
			}
			check("result", result.Compaction)

			data, err := json.Marshal(f.rec.Snapshot())
			if err != nil {
				t.Fatal(err)
			}
			var doc record.Document
			if err := json.Unmarshal(data, &doc); err != nil {
				t.Fatal(err)
			}
			if len(doc.Compactions) != 1 {
				t.Fatalf("saved compactions = %d, want 1", len(doc.Compactions))
			}
			check("saved record", &doc.Compactions[0])
			for _, event := range doc.Events {
				if ended, ok := event.(core.CompactionEnded); ok {
					check("saved compaction_ended event", ended.Compaction)
					return
				}
			}
			t.Fatal("no saved compaction_ended event")
		})
	}
}

// A merge names the cause of its Recap's failure as the closing of a Segment
// does: by the code the error carries.
func TestAFailedMergeKeepsTheCodeOfItsRecapsFailure(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		writer compaction.RecapWriter
		cause  models.ErrorCode
	}{
		"too long":    {compaction.ModelRecap{Model: errModel{models.ErrorOf(models.CodeContextOverflow, "too long")}}, models.CodeContextOverflow},
		"plain error": {compaction.ModelRecap{Model: errModel{errors.New("gateway down")}}, models.CodeModelFailure},
		"panic":       {panickingRecap{}, models.CodeExtensionFailure},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := segmentsFixture(t, 4, numberedRecap{})
			before := len(f.rec.Events())
			result := mustMerge(t, f.rec, mergeConfig{BudgetTokens: 1, Recap: tc.writer})
			failed := failedOf(t, f.rec.Events()[before:])
			if result.Reason != compaction.MergeReasonRecapFailed || result.Error == "" || failed.Cause != tc.cause {
				t.Errorf("merge = %+v and its Event has cause %q, want recap_failed and %q", result, failed.Cause, tc.cause)
			}
		})
	}
}

func (panickingRecap) WriteMergeRecap(context.Context, compaction.MergeRequest) (models.Message, error) {
	panic("merge recap exploded")
}
