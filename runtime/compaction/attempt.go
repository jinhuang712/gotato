package compaction

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// attempt is one start of a compaction: its compaction_started Event is out,
// and one compaction_ended, which the write of its Checkpoint makes, or one
// compaction_failed ends it.
type attempt struct {
	compacting

	at time.Time
}

// begin starts an attempt.
func (c compacting) begin() attempt {
	c.store.Emit(core.CompactionStarted{Header: sessionHeader(c.store), Why: c.why})
	return attempt{compacting: c, at: time.Now()}
}

// fail ends the attempt, which err dropped, and returns err. usage is what its
// Recap had cost.
func (a attempt) fail(err error, usage *models.Usage) error {
	a.failed(causeOf(err, models.CodeStoreFailure), errorText(err), usage)
	return err
}

// failed ends the attempt with the cause and the public text of its failure.
func (a attempt) failed(cause models.ErrorCode, text string, usage *models.Usage) {
	a.store.Emit(core.CompactionFailed{
		Header: sessionHeader(a.store), Why: a.why, Cause: cause, Error: text, RecapUsage: usage, ElapsedMS: millisSince(a.at),
	})
}

// compaction is the record of an attempt that changes the Context from r to
// after. The caller adds what was closed or merged.
func (a attempt) compaction(r reading, after []models.Message, recap recapOutcome) core.Compaction {
	before := r.messages()
	beforeBytes, _ := json.Marshal(before)
	afterBytes, _ := json.Marshal(after)
	return core.Compaction{
		At:                    time.Now().UTC(),
		Recap:                 recap.name,
		RecapError:            recap.failure,
		RecapErrorText:        recap.failureText,
		RecapUsage:            recap.usage,
		RecapElapsedMS:        recap.elapsedMS,
		SuggestedBudgetTokens: recap.suggestedBudgetTokens,
		TokensBefore:          r.tokens(before),
		TokensAfter:           r.tokens(after),
		TokenRate:             float64(r.rate),
		BytesBefore:           len(beforeBytes),
		BytesAfter:            len(afterBytes),
		CeilingTokens:         a.limits.ceiling,
		SoftCeilingTokens:     a.limits.soft,
		ElapsedMS:             millisSince(a.at),
	}
}

const (
	// recapNone is the Compaction.Recap of a Segment that has none.
	recapNone = "none"
	// recapSkippedOverflow is the Compaction.RecapError of a compaction that ran
	// because the provider refused a request as too long, and whose Recap needs
	// the Context: that request would be refused again, so the writer is not
	// asked.
	recapSkippedOverflow = "skipped_overflow"
	// recapEmpty is the Compaction.RecapError of a writer that returned no text.
	recapEmpty = "empty_recap"
)

// recapOutcome is what came of asking for a Recap: the writer's name and the
// text, or recapNone and why. failure is empty when no writer was asked, and
// failureText holds the public text of an error.
type recapOutcome struct {
	name, text, failure, failureText string
	suggestedBudgetTokens            int
	usage                            *models.Usage
	// cacheKey is the key of the Context the Recap was asked after.
	cacheKey  string
	elapsedMS float64
}

// ask makes the one call of writer that write is, and returns what came of it.
// Whether a Recap that failed costs the Segment its Recap or drops the attempt
// is the caller's to say. The only error is that of a ctx that was canceled,
// which drops it here.
func (a attempt) ask(ctx context.Context, writer RecapWriter, write func(context.Context) (models.Message, error)) (recapOutcome, error) {
	began := time.Now()
	message, err := models.Message{}, error(nil)
	if panicked := guardPanic("RecapWriter", func() { message, err = write(ctx) }); panicked != nil {
		message, err = models.Message{}, panicked
	}
	out := recapOutcome{name: recapNone, usage: usagePtr(message.Usage), elapsedMS: millisSince(began)}
	if canceled := ctx.Err(); canceled != nil {
		return recapOutcome{}, a.fail(canceled, out.usage)
	}
	text := strings.TrimSpace(models.TextOf(message))
	switch {
	case errors.Is(err, ErrNoRecapContext) && a.why == core.CompactionWhyOverflow:
		out.failure = recapSkippedOverflow
	case err != nil:
		out.failure, out.failureText = string(causeOf(err, models.CodeModelFailure)), errorText(err)
	case text == "":
		out.failure = recapEmpty
	default:
		out.name, out.text = writer.Name(), text
	}
	return out, nil
}

// writeRecap asks the Compactor's writer for the Recap of the closed Messages.
// next builds the request a model writes it after; nil means there is none.
func (a attempt) writeRecap(ctx context.Context, closed []models.Message, next func(context.Context) (models.ModelRequest, error)) (recapOutcome, error) {
	if a.Recap == nil {
		return recapOutcome{name: recapNone}, nil
	}
	from, _, _ := stamps(closed, a.store.Position)
	request := RecapRequest{Segment: a.store.NextSegment(), Closed: cloneAll(closed), From: from, Location: a.Location, afterRefusal: a.refused != nil}
	if a.why != core.CompactionWhyOverflow {
		request.SegmentBudgetTokens = a.limits.advice()
	}
	suggested := 0
	out, err := a.ask(ctx, a.Recap, func(ctx context.Context) (models.Message, error) {
		if next != nil {
			built, err := next(ctx)
			request.Context = &built
			if err != nil {
				return models.Message{}, err
			}
		}
		message, err := a.Recap.WriteRecap(ctx, request)
		suggested = historyBudget(message, request.SegmentBudgetTokens)
		return message, err
	})
	if request.Context != nil {
		out.cacheKey = request.Context.CacheKey
	}
	if out.failure == "" {
		out.suggestedBudgetTokens = suggested
	}
	return out, err
}

// millisSince returns the milliseconds since began.
func millisSince(began time.Time) float64 {
	return float64(time.Since(began)) / float64(time.Millisecond)
}

func usagePtr(u models.Usage) *models.Usage {
	if u == (models.Usage{}) {
		return nil
	}
	return &u
}
