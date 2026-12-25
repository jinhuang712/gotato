package compaction

import (
	"context"
	"encoding/json"
	"slices"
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
func (c compacting) begin(ctx context.Context) attempt {
	c.store.Emit(ctx, core.CompactionStarted{Header: sessionHeader(c.store), Why: c.why})
	return attempt{compacting: c, at: time.Now()}
}

// fail ends the attempt, which err dropped, and returns err. recap is what came
// of its Recap, the zero value before one was asked for.
func (a attempt) fail(ctx context.Context, err error, recap recapOutcome) error {
	a.failed(ctx, causeOf(err, models.CodeStoreFailure), errorText(err), recap)
	return err
}

// failed ends the attempt with the cause and the public text of its failure.
func (a attempt) failed(ctx context.Context, cause models.ErrorCode, text string, recap recapOutcome) {
	a.store.Emit(ctx, core.CompactionFailed{
		Header: sessionHeader(a.store), Why: a.why, Cause: cause, Error: text,
		RecapUsage: recap.usage, RecapElapsedMS: recap.elapsedMS, ElapsedMS: millisSince(a.at),
	})
}

// retried tells that the request for the attempt's Recap is sent again.
func (a attempt) retried(ctx context.Context, retry models.ModelRetry) {
	a.store.Emit(ctx, core.ModelRetried{Header: sessionHeader(a.store), Attempt: retry.Attempt, WaitMS: millis(retry.Wait), Error: retry.Error})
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
	telling := withRetryTeller(ctx, func(retry models.ModelRetry) { a.retried(ctx, retry) })
	if panicked := guardPanic("RecapWriter", func() { message, err = write(telling) }); panicked != nil {
		message, err = models.Message{}, panicked
	}
	out := recapOutcome{name: recapNone, usage: usagePtr(message.Usage), elapsedMS: millisSince(began)}
	if canceled := ctx.Err(); canceled != nil {
		return recapOutcome{}, a.fail(ctx, canceled, out)
	}
	text := strings.TrimSpace(models.TextOf(message))
	switch {
	case err != nil:
		out.failure, out.failureText = string(causeOf(err, models.CodeModelFailure)), errorText(err)
	case text == "":
		out.failure = recapEmpty
	default:
		out.name, out.text = writer.Name(), text
	}
	return out, nil
}

// writeRecap asks the Compactor's writer for the Recap of the first cut Messages
// of r's tail. The request a model writes it after ends with them, so the Recap
// tells nothing of what stays, and a prompt that waits for its reply is not
// answered in its place.
func (a attempt) writeRecap(ctx context.Context, r reading, cut int) (recapOutcome, error) {
	if a.Recap == nil {
		return recapOutcome{name: recapNone}, nil
	}
	closed := r.tail[:cut]
	from, _, _ := stamps(closed, a.store.Position)
	request := RecapRequest{
		Segment: a.store.NextSegment(), Closed: cloneAll(closed), From: from, Location: a.Location,
		SegmentBudgetTokens: a.limits.advice(), afterRefusal: a.refused,
	}
	suggested := 0
	out, err := a.ask(ctx, a.Recap, func(ctx context.Context) (models.Message, error) {
		if a.context != nil {
			built, err := a.context(ctx, slices.Concat(flatten(r.segments), closed))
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
func millisSince(began time.Time) float64 { return millis(time.Since(began)) }

func millis(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

func usagePtr(u models.Usage) *models.Usage {
	if u == (models.Usage{}) {
		return nil
	}
	return &u
}
