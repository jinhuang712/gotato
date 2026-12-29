package record

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// Each Checkpoint Event gives back the whole state that was put in it, but for
// what a kind has no field for: a Record's first Entry starts with no Run open
// and nothing waiting.
func TestEveryCheckpointHoldsTheWholeState(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 10, 24, 9, 0, 0, 0, time.UTC)
	whole := checkpoint{
		tail:        []models.Message{models.UserMessage("hi")},
		positions:   []core.MessagePosition{{ID: "m1", Number: 3, Time: at}},
		segments:    []int{1, 2},
		compactions: []core.Compaction{{Segment: 1}},
		metadata:    map[string]string{"title": "Draft"},
		notices:     []core.PendingNotice{{Message: models.Message{ID: "n1"}}},
		queued:      []core.PendingMessage{{MessageID: "m2", Source: core.MessageSourceSteer, RunID: "run-5"}},
		runs:        4,
		usage:       models.Usage{InputTokens: 7},
		lastRunEnd:  at,
		running:     "run-5",
	}
	fields := reflect.ValueOf(whole)
	for i := range fields.NumField() {
		if fields.Field(i).IsZero() {
			t.Fatalf("the test leaves checkpoint.%s empty, so it cannot see it lost", fields.Type().Field(i).Name)
		}
	}
	first, rewound := whole, whole
	first.running, first.notices, first.queued = "", nil, nil
	rewound.running = ""
	for _, tc := range []struct {
		name  string
		event core.Event
		want  checkpoint
	}{
		{"session_created", whole.created(core.SessionCreated{}), first},
		{"compaction_ended", whole.compacted(core.CompactionEnded{}), whole},
		{"session_rewound", whole.rewound(core.SessionRewound{}), rewound},
	} {
		got, ok := checkpointOf(tc.event)
		if !ok || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s gives back %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// A notice that an earlier version stored has no Message, and none waits for it.
func TestANoticeWithNoMessageDoesNotWait(t *testing.T) {
	t.Parallel()
	var queued core.NoticeQueued
	if err := json.Unmarshal([]byte(`{"kind":"notice_queued","message_id":"n1","notice_kind":"deploy","source":"service","text":"under way"}`), &queued); err != nil {
		t.Fatal(err)
	}
	var s state
	s.fold(queued)
	s.restore(checkpoint{notices: []core.PendingNotice{{Number: 3}}})
	if len(s.notices) != 0 {
		t.Errorf("notices that wait = %+v, want none", s.notices)
	}
}
