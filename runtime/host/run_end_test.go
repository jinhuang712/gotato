package host_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/store"
)

// whysOf lists why each compaction of a stored Session ran, in order.
func whysOf(t *testing.T, st store.Store, id string) []core.CompactionWhy {
	t.Helper()
	events, err := store.StoredEvents(context.Background(), st.Records, id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var whys []core.CompactionWhy
	for _, event := range events {
		if ended, ok := event.(core.CompactionEnded); ok {
			whys = append(whys, ended.Why)
		}
	}
	return whys
}

// A Run that leaves its Session past the soft ceiling is followed at once by
// its compaction, with no clock moved and no Run after it, and the Session is
// released and kept warm.
func TestASessionPastTheSoftCeilingIsCompactedWhenItsRunEnds(t *testing.T) {
	t.Parallel()
	st := testkit.MemStore()
	runner := warmInstance(t, st, "a", newFakeClock(), warmAgent{windowedEcho{window: 200_000, tier: 50}, host.WarmPolicy{}})
	first := runOn(t, runner, "", strings.Repeat("one ", 100))
	runOn(t, runner, first.SessionID, strings.Repeat("two ", 100))
	testkit.Eventually(t, "the compaction past the soft ceiling", func() bool {
		return slices.Equal(whysOf(t, st, first.SessionID), []core.CompactionWhy{core.CompactionWhyPastSoftCeiling})
	})
	testkit.Eventually(t, "the Session to be kept warm", func() bool { return runner.WarmSessions() == 1 })
	checkReleased(t, st, first.SessionID, "a")
}

// With the idle compaction turned off, nothing compacts after a Run, and the
// next Run compacts before its first call.
func TestWithIdleCompactionOffTheNextRunCompactsPastTheSoftCeiling(t *testing.T) {
	t.Parallel()
	st := testkit.MemStore()
	runner := warmInstance(t, st, "a", newFakeClock(), warmAgent{windowedEcho{window: 200_000, tier: 50}, host.WarmPolicy{NoIdleCompaction: true}})
	first := runOn(t, runner, "", strings.Repeat("one ", 100))
	runOn(t, runner, first.SessionID, strings.Repeat("two ", 100))
	if got := whysOf(t, st, first.SessionID); len(got) != 0 {
		t.Fatalf("compactions = %v after the Run, want none", got)
	}
	runOn(t, runner, first.SessionID, strings.Repeat("three ", 100))
	if got := whysOf(t, st, first.SessionID); !slices.Equal(got, []core.CompactionWhy{core.CompactionWhyPastSoftCeiling}) {
		t.Fatalf("compactions = %v, want one past_soft_ceiling at the Run's start", got)
	}
}
