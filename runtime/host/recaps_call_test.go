package host

import (
	"context"
	"errors"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A Recap under way ends another compaction only when its writer was shown all
// that one closes, and the Session still holds what the writer was shown.
func TestWhatARecapUnderWayServes(t *testing.T) {
	t.Parallel()
	call := recapAbout{segment: 2, shown: []models.MessageID{"a", "b", "c"}, closed: "b"}
	merge := recapAbout{merged: []int{1, 2}, at: 40}
	for _, tc := range []struct {
		name     string
		call, by recapAbout
		want     bool
	}{
		{"a prompt came after it", call, recapAbout{segment: 2, shown: []models.MessageID{"a", "b", "c", "d"}, closed: "c"}, true},
		{"a later message closes too", call, recapAbout{segment: 2, shown: []models.MessageID{"a", "b", "c", "d"}, closed: "d"}, false},
		{"the Session went back", call, recapAbout{segment: 2, shown: []models.MessageID{"a", "b", "x"}, closed: "b"}, false},
		{"another Segment", call, recapAbout{segment: 3, shown: call.shown, closed: "b"}, false},
		{"the same merge", merge, recapAbout{merged: []int{1, 2}, at: 40}, true},
		{"a merge of one more", merge, recapAbout{merged: []int{1, 2, 3}, at: 60}, false},
		{"the same numbers after the Session went back", merge, recapAbout{merged: []int{1, 2}, at: 44}, false},
		{"a Segment for a merge", call, merge, false},
	} {
		if got := tc.call.serves(tc.by); got != tc.want {
			t.Errorf("%s: serves = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A compaction canceled before it asks for its Recap starts no call.
func TestACanceledCompactionAsksForNoRecap(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var calls recaps
	_, err := calls.ask(ctx, "s", recapAbout{segment: 1}, func(context.Context) (models.Message, error) {
		return models.Message{}, nil
	})
	if !errors.Is(err, context.Canceled) || len(calls.calls) != 0 {
		t.Fatalf("err = %v with %d calls under way, want canceled and none", err, len(calls.calls))
	}
}
