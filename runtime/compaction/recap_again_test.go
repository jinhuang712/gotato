package compaction_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// brokenOff is a Model whose first reply breaks off after some text. Like the
// model bridge, it sends the request again only when its caller hears of it.
type brokenOff struct {
	testkit.EchoModel

	retry models.ModelRetry
	used  models.Usage
}

func (m brokenOff) Stream(ctx context.Context, _ models.ModelRequest) (models.ModelStream, error) {
	usage := models.ModelEvent{Kind: models.ModelEventKindUsage, Usage: m.used}
	return &brokenOffStream{ctx: ctx, retry: m.retry, left: slices.Concat(
		testkit.Script{{Kind: models.ModelEventKindTextDelta, Text: "## What happened\n- half a"}, usage, {}},
		testkit.Script{usage}, testkit.Text(goodRecap),
	)}, nil
}

// brokenOffStream sends the events of left. The empty one is where the reply
// breaks off.
type brokenOffStream struct {
	ctx   context.Context
	retry models.ModelRetry
	left  testkit.Script
}

func (s *brokenOffStream) Recv(ctx context.Context) (models.ModelEvent, error) {
	next := s.left[0]
	s.left = s.left[1:]
	if next.Kind != "" {
		return next, nil
	}
	if !models.ReportModelRetry(s.ctx, s.retry) {
		return models.ModelEvent{}, models.ErrorOf(models.CodeModelFailure, "the stream was cut off")
	}
	return s.Recv(ctx)
}

func (s *brokenOffStream) Close() error { return nil }

// ownRecap is a team's own writer, which reads the stream of its Model and
// keeps every piece of text.
type ownRecap struct{ model models.Model }

func (w ownRecap) Name() string                                       { return "own" }
func (w ownRecap) Validate() error                                    { return nil }
func (w ownRecap) WithAgentModel(models.Model) compaction.RecapWriter { return w }

func (w ownRecap) WriteRecap(ctx context.Context, _ compaction.RecapRequest) (models.Message, error) {
	stream, err := w.model.Stream(ctx, models.ModelRequest{})
	if err != nil {
		return models.Message{}, err
	}
	said := ""
	for {
		event, err := stream.Recv(ctx)
		if err != nil {
			return models.Message{}, err
		}
		if event.Kind == models.ModelEventKindDone {
			return models.AssistantMessage(said), nil
		}
		said += event.Text
	}
}

// kindsAndRetry returns the kinds of events, and checks the model_retried of a
// brokenOff among them.
func kindsAndRetry(t *testing.T, events []core.Event) []core.EventKind {
	t.Helper()
	kinds := make([]core.EventKind, 0, len(events))
	for _, event := range events {
		kinds = append(kinds, event.Kind())
		if e, ok := event.(core.ModelRetried); ok && (e.Attempt != 1 || e.WaitMS != 43_000 || e.Error == "" || e.RunID != "") {
			t.Errorf("model_retried = %+v, want attempt 1 after 43 s, with why and no Run", e)
		}
	}
	return kinds
}

// A reply with a Recap that breaks off is asked for again, as that of a Turn is:
// the compaction tells of it while it waits, and the Segment has the whole Recap
// and counts both requests. A writer of a team's own, which does not drop the
// half it has, is never given the text twice.
func TestARecapThatBreaksOffIsAskedForAgain(t *testing.T) {
	t.Parallel()
	model := brokenOff{
		retry: models.ModelRetry{Attempt: 1, Wait: 43 * time.Second, Error: "the stream was cut off"},
		used:  models.Usage{InputTokens: 900, OutputTokens: 30, TotalTokens: 930},
	}
	for name, tc := range map[string]struct {
		writer compaction.RecapWriter
		recap  string
		kinds  []core.EventKind
	}{
		"the model's": {compaction.ModelRecap{Model: model}, strings.TrimSpace(goodRecap), []core.EventKind{
			core.EventKindCompactionStarted, core.EventKindModelRetried, core.EventKindSegmentClosed, core.EventKindCompactionEnded,
		}},
		"a team's own": {ownRecap{model}, "", []core.EventKind{
			core.EventKindCompactionStarted, core.EventKindSegmentClosed, core.EventKindCompactionEnded,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			threeRuns(f)
			before := len(f.rec.Events())
			result := mustCompact(t, f.rec, compaction.Compactor{Recap: tc.writer}, compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
			if got := f.rec.Segments()[0].Recap; got != tc.recap {
				t.Errorf("the Segment's Recap is %q, want %q", got, tc.recap)
			}
			if kinds := kindsAndRetry(t, f.rec.Events()[before:]); !slices.Equal(kinds, tc.kinds) {
				t.Errorf("Events = %v, want %v", kinds, tc.kinds)
			}
			if tc.recap == "" {
				return
			}
			if used := result.Compaction.RecapUsage; used == nil || *used != model.used.Add(model.used) {
				t.Errorf("the Recap used %+v, want what both requests did", used)
			}
		})
	}
}
