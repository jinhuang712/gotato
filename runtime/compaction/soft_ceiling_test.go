package compaction_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// costly is a final answer whose request the provider reported at 9,500 tokens.
func costly(text string) testkit.Script {
	script := testkit.Text(text)
	script[len(script)-1].Usage = models.Usage{InputTokens: 9000, OutputTokens: 500}
	return script
}

// A Run that grows past the soft ceiling goes on uncompacted; the next Run
// compacts before its first call, and the one after, below the soft ceiling
// again, does not.
func TestARunPastTheSoftCeilingIsCompactedAtItsStartAndNotInItsMiddle(t *testing.T) {
	t.Parallel()
	l := newLive(t, compaction.Compactor{SoftCeilingTokens: 5000})
	l.must(testkit.NewFakeModel(answering("earlier answer")), "an earlier question")
	long := &stepModel{steps: []any{calling("1", 400, 10), calling("2", 9000, 1000), costly("all done")}}
	result, err := l.run(long, "investigate", strings.Repeat("log line ", 350))
	if err != nil || result.Status != core.RunStatusCompleted || long.calls() != 3 {
		t.Fatalf("result = %+v, %d calls, err = %v", result, long.calls(), err)
	}
	if got := whyOf(l.writer.Record()); len(got) != 0 {
		t.Fatalf("compactions = %v in the middle of a Run, want none", got)
	}
	next := &stepModel{steps: []any{answering("next answer")}}
	if result, err := l.run(next, "a new question", "ok"); err != nil || result.Status != core.RunStatusCompleted {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if got := whyOf(l.writer.Record()); !slices.Equal(got, []core.CompactionWhy{core.CompactionWhyPastSoftCeiling}) {
		t.Fatalf("compactions = %v, want one past_soft_ceiling", got)
	}
	if first := models.TextOf(next.requests[0].Messages[0]); !strings.Contains(first, `<segment n="1"`) {
		t.Fatalf("the Run's first request starts with %q, want the Segment", first)
	}
	l.must(testkit.NewFakeModel(answering("and again")), "one more question")
	if got := whyOf(l.writer.Record()); len(got) != 1 {
		t.Fatalf("compactions = %v below the soft ceiling, want still one", got)
	}
}

// The Trigger is told the soft ceiling in force, and the Segments' budget is
// that of the lower of the two ceilings.
func TestTheSegmentBudgetFollowsTheLowerCeiling(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name               string
		policy             compaction.CompactPolicy
		wantSoft, wantBudg int
	}{
		{"the ceiling alone", compaction.CompactPolicy{CeilingTokens: 100_000}, 0, 6_000},
		{"a soft ceiling below it", compaction.CompactPolicy{CeilingTokens: 100_000, SoftCeilingTokens: 20_000}, 20_000, 4_000},
		{"a soft ceiling above it", compaction.CompactPolicy{CeilingTokens: 100_000, SoftCeilingTokens: 300_000}, 300_000, 6_000},
		{"a soft ceiling alone", compaction.CompactPolicy{SoftCeilingTokens: 20_000}, 20_000, 4_000},
		{"a negative soft ceiling is off", compaction.CompactPolicy{CeilingTokens: 100_000, SoftCeilingTokens: -1}, 0, 6_000},
	} {
		var seen []compaction.TurnState
		trigger := triggerFunc(func(state compaction.TurnState) (core.CompactionWhy, bool) {
			seen = append(seen, state)
			return "", false
		})
		l := newLive(t, compaction.Compactor{CompactPolicy: tc.policy, Trigger: trigger})
		l.must(testkit.NewFakeModel(answering("hello")), "hi")
		if len(seen) != 1 || seen[0].SoftCeilingTokens != tc.wantSoft || seen[0].BudgetTokens != tc.wantBudg {
			t.Errorf("%s: the Trigger saw %+v, want soft %d and budget %d", tc.name, seen, tc.wantSoft, tc.wantBudg)
		}
	}
}

// The next Run's compaction past the soft ceiling is pending, as one past the
// ceiling is.
func TestPendingForCountsTheSoftCeiling(t *testing.T) {
	t.Parallel()
	l := newLive(t, compaction.Compactor{SoftCeilingTokens: 5000})
	l.must(testkit.NewFakeModel(answering("short")), "hi")
	if _, due := l.auto.PendingFor(models.ModelRequest{}); due {
		t.Fatal("a short Session is pending")
	}
	l.must(testkit.NewFakeModel(costly("long")), "again")
	if why, due := l.auto.PendingFor(models.ModelRequest{}); !due || why != core.CompactionWhyPastSoftCeiling {
		t.Fatalf("a Session whose last call reported 9500 tokens is pending %v, why %q", due, why)
	}
}
