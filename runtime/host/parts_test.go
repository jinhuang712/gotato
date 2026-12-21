package host_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// keepLast is a user's Cutter: only the last Message stays word for word.
type keepLast struct{}

func (keepLast) Cut(stretch []models.Message, _ compaction.CutInfo) int { return len(stretch) - 1 }

// listBuilder is a user's Builder: one line per Message, no refs.
type listBuilder struct{}

func (listBuilder) Build(closed []models.Message, _ compaction.SegmentInfo) (core.Segment, error) {
	var lines []string
	for _, m := range closed {
		lines = append(lines, string(m.Role)+": "+models.TextOf(m))
	}
	return core.Segment{Messages: []models.Message{models.UserMessage(strings.Join(lines, "\n"))}}, nil
}

// A step is replaced without copying the rest: an Agent whose Compactor sets
// only a Cutter and a Builder gets them on demand, and the frame keeps its
// guarantees around them (the Segment is stamped and written once).
func TestAnAgentsCompactorPartsAreUsedOnDemand(t *testing.T) {
	t.Parallel()
	agent := profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}, Compact: compaction.Compactor{Cut: keepLast{}, Builder: listBuilder{}}}
	runner, st := newRunner(t, agent)
	ctx := context.Background()
	var id string
	for _, prompt := range []string{"one", "two", "three"} {
		result, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: prompt})
		if err != nil {
			t.Fatal(err)
		}
		id = result.SessionID
	}
	result, err := runner.Compact(ctx, id, compaction.CompactConfig{})
	if err != nil || !result.Replaced {
		t.Fatalf("compact = %+v, %v", result, err)
	}
	rec, err := store.View(ctx, st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	if tail := rec.Tail(); len(tail) != 1 {
		t.Fatalf("the Agent's Cutter kept %d Messages, want 1", len(tail))
	}
	segments := rec.Segments()
	if len(segments) != 1 || segments[0].Number != 1 || segments[0].Messages[0].ID != "segment-1-1" || !strings.Contains(models.TextOf(segments[0].Messages[0]), "user: one") {
		t.Fatalf("Segments = %+v", segments)
	}
	if segments[0].Source.FromNumber == 0 {
		t.Fatalf("the frame did not stamp where the Segment's Messages are: %+v", segments[0].Source)
	}
	// An on-demand KeepMessages replaces the Cutter for that call alone.
	more, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "four"})
	if err != nil {
		t.Fatal(err)
	}
	if result, err = runner.Compact(ctx, more.SessionID, compaction.CompactConfig{KeepMessages: 2}); err != nil || !result.Replaced {
		t.Fatalf("compact = %+v, %v", result, err)
	}
	if rec, err = store.View(ctx, st.Records, id); err != nil || len(rec.Tail()) != 2 {
		t.Fatalf("KeepMessages 2 kept %d Messages, %v", len(rec.Tail()), err)
	}
}

// wrappedRecap is a user's writer around a ModelRecap: it gets the Agent's
// model through WithAgentModel, not through a match on ModelRecap's type.
type wrappedRecap struct{ inner compaction.ModelRecap }

func (w wrappedRecap) Name() string { return "wrapped" }
func (w wrappedRecap) WriteRecap(ctx context.Context, request compaction.RecapRequest) (models.Message, error) {
	return w.inner.WriteRecap(ctx, request)
}
func (w wrappedRecap) WithAgentModel(model models.Model) compaction.RecapWriter {
	return wrappedRecap{inner: w.inner.WithAgentModel(model).(compaction.ModelRecap)}
}
func (w wrappedRecap) Validate() error { return w.inner.Validate() }

func TestAWrappedRecapWriterGetsTheAgentsModel(t *testing.T) {
	t.Parallel()
	runner, _ := newRunner(t, profile.AgentProfile{Name: "echo", Model: windowedEcho{window: 1 << 20}, Compact: compaction.Compactor{Recap: wrappedRecap{}}})
	ctx := context.Background()
	var id string
	for _, prompt := range []string{"one", "two", "three"} {
		result, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: prompt})
		if err != nil {
			t.Fatal(err)
		}
		id = result.SessionID
	}
	if result, err := runner.Compact(ctx, id, compaction.CompactConfig{}); errors.Is(err, compaction.ErrNoRecapModel) {
		t.Fatalf("compact = %+v, %v: the wrapped ModelRecap got no Model", result, err)
	}
}

// panicsOnModel is a writer whose WithAgentModel panics: the Runner keeps it as
// it was and the compaction goes on, rather than the Runner crashing.
type panicsOnModel struct{ compaction.TruncateRecap }

func (panicsOnModel) WithAgentModel(models.Model) compaction.RecapWriter { panic("no model for you") }

func TestARecapWriterThatPanicsOnTheAgentsModelDoesNotCrashTheRunner(t *testing.T) {
	t.Parallel()
	runner, _ := newRunner(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}, Compact: compaction.Compactor{Recap: panicsOnModel{}}})
	ctx := context.Background()
	result, err := runner.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Compact(ctx, result.SessionID, compaction.CompactConfig{}); err != nil {
		t.Fatalf("compact: %v", err)
	}
}
