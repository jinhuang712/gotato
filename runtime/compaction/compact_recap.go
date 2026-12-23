package compaction

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// recapSkippedOverflow is the Compaction.RecapError of a compaction that ran
// because the provider refused a request as too long, and whose Recap needs the
// Context: that request would be refused again, so the writer is not asked.
const recapSkippedOverflow = "skipped_overflow"

// recapEmpty is the Compaction.RecapError of a writer that returned no text.
const recapEmpty = "empty_recap"

// recapOutcome is what writeRecap found: the writer's name and the text,
// "none" and empty when there is no Recap, the usage of the model call if one
// was made, and failure, the reason a Recap that was asked for is missing
// (empty when there is no writer). failureText holds any public error message.
type recapOutcome struct {
	name, text, failure, failureText string
	suggestedBudgetTokens            int
	usage                            *models.Usage
	// cacheKey is the key of the Context the Recap was asked after.
	cacheKey  string
	elapsedMS float64
}

// recapCause names a Recap writer's failure for Compaction.RecapError: its
// code, or model_failure for an error that has none.
func recapCause(err error) string {
	var runtime *models.RuntimeError
	var overflow interface{ ContextOverflow() bool }
	switch {
	case errors.As(err, &runtime) && runtime != nil:
		return string(runtime.Code)
	case errors.As(err, &overflow) && overflow.ContextOverflow():
		return string(models.CodeContextOverflow)
	case errors.Is(err, context.DeadlineExceeded):
		return string(models.CodeDeadlineExceeded)
	case errors.Is(err, context.Canceled):
		return string(models.CodeCanceled)
	}
	return string(models.CodeModelFailure)
}

// writeRecap asks the Recap writer for the Recap of the closed Messages. A
// Recap that fails costs the Segment its Recap, not the compaction, and the
// outcome says why; only a canceled ctx is an error, after a
// compaction_failed Event.
func writeRecap(ctx context.Context, store SegmentStore, call compactCall, closed []models.Message, why core.CompactionWhy) (recapOutcome, error) {
	out := recapOutcome{name: "none"}
	if call.Recap == nil {
		return out, nil
	}
	recapStart := time.Now()
	request := RecapRequest{Segment: store.NextSegment(), Closed: cloneAll(closed), From: stretchStart(closed, store.Position), Location: call.Location}
	if why != core.CompactionWhyOverflow {
		request.SegmentBudgetTokens = call.adviceLimit()
	}
	built, contextErr := recapContext(ctx, call.context)
	request.Context = built
	if built != nil {
		out.cacheKey = built.CacheKey
	}
	var message models.Message
	var writeErr error
	if contextErr == nil {
		message, writeErr = guardedCall2(ctx, call.Recap.WriteRecap, request)
	}
	out.elapsedMS = elapsedMillis(recapStart)
	out.usage = usagePtr(message.Usage)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return recapOutcome{}, failCompaction(store, why, ctxErr, out.usage, call.started)
	}
	text := strings.TrimSpace(models.TextOf(message))
	if out.failed(cmp.Or(contextErr, writeErr), text, why) {
		return out, nil
	}
	out.name, out.text = call.Recap.Name(), text
	out.suggestedBudgetTokens = historyBudget(message, request.SegmentBudgetTokens)
	return out, nil
}

// failed notes why there is no Recap, and reports whether there is none: err
// ended it, or the model wrote no text.
func (out *recapOutcome) failed(err error, text string, why core.CompactionWhy) bool {
	switch {
	case errors.Is(err, ErrNoRecapContext) && why == core.CompactionWhyOverflow:
		out.failure = recapSkippedOverflow
	case err != nil:
		out.failure, out.failureText = recapCause(err), errorText(err)
	case text == "":
		out.failure = recapEmpty
	default:
		return false
	}
	return true
}

func recapContext(ctx context.Context, build func(context.Context) (models.ModelRequest, error)) (*models.ModelRequest, error) {
	if build == nil {
		return nil, nil
	}
	request, err := guardedCall(ctx, build)
	return &request, err
}

func usagePtr(u models.Usage) *models.Usage {
	if u == (models.Usage{}) {
		return nil
	}
	return &u
}
