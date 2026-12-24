package timeline_test

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// A rewind leaves behind what follows the Event it kept, and one that was left
// behind itself leaves nothing behind.
func TestRewindsSayWhatTheConversationHolds(t *testing.T) {
	t.Parallel()
	const last = 12
	for _, tc := range []struct {
		name  string
		went  []core.SessionRewound
		holds []uint64
	}{
		{"none", nil, []uint64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}},
		{"one", []core.SessionRewound{{Number: 6, Kept: 3}}, []uint64{1, 2, 3, 7, 8, 9, 10, 11, 12}},
		{"one after another", []core.SessionRewound{{Number: 6, Kept: 3}, {Number: 10, Kept: 7}}, []uint64{1, 2, 3, 7, 11, 12}},
		{"one that left the other behind", []core.SessionRewound{{Number: 6, Kept: 3}, {Number: 10, Kept: 5}}, []uint64{1, 2, 3, 4, 5, 11, 12}},
	} {
		var rewinds timeline.Rewinds
		for _, e := range tc.went {
			rewinds.Add(e)
		}
		var holds []uint64
		for number := uint64(1); number <= last; number++ {
			if rewinds.Hold(number) {
				holds = append(holds, number)
			}
		}
		if !slices.Equal(holds, tc.holds) {
			t.Errorf("%s: the conversation holds %v, want %v", tc.name, holds, tc.holds)
		}
	}
}
