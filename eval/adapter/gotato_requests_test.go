package adapter

import (
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// Every request that was paid for is in the trace, also one whose reply broke
// off before its first text and left no Event: it stands where it was sent, with
// what the end of the Turn says beside its replies.
func TestARequestWithNoReplyIsCounted(t *testing.T) {
	started := func(id models.MessageID) core.Event {
		return core.ReplyStarted{RunID: "run", Turn: 1, MessageID: id}
	}
	ended := func(id models.MessageID, input uint64) core.Event {
		return core.ReplyEnded{RunID: "run", Turn: 1, Message: models.Message{ID: id, Usage: models.Usage{InputTokens: input}}}
	}
	turn := func(input uint64) core.Event {
		return core.TurnEnded{RunID: "run", Turn: 1, Usage: models.Usage{InputTokens: input}}
	}
	retried := core.ModelRetried{RunID: "run", Turn: 1}
	const unknown = 0
	for name, c := range map[string]struct {
		events []core.Event
		inputs []uint64
	}{
		"sent again after some reasoning": {[]core.Event{started("a"), retried, started("b"), ended("b", 100), turn(190)}, []uint64{90, 100}},
		"sent again before any output":    {[]core.Event{started("a"), retried, ended("a", 100), turn(190)}, []uint64{100, 90}},
		"stopped before the first text":   {[]core.Event{started("a"), turn(90)}, []uint64{90}},
		"nothing told of it":              {[]core.Event{started("a"), retried, started("b"), ended("b", 100), turn(100)}, []uint64{unknown, 100}},
		"the process was stopped":         {[]core.Event{started("a")}, []uint64{unknown}},
		"a turn_ended of the last reply":  {[]core.Event{started("a"), ended("a", 90), started("b"), ended("b", 100), turn(100)}, []uint64{90, 100}},
	} {
		var inputs []uint64
		for _, r := range parseGotato(append([]core.Event{core.TurnStarted{RunID: "run", Turn: 1}}, c.events...)).Requests {
			if r.Usage == nil {
				inputs = append(inputs, unknown)
				continue
			}
			inputs = append(inputs, r.InputTokens)
		}
		if !slices.Equal(inputs, c.inputs) {
			t.Errorf("%s: the requests took %v tokens, want %v", name, inputs, c.inputs)
		}
	}
}

// A request the provider refused is timed from when it was sent last, since the
// wait before that is not the time the model took. The trace holds the wait
// apart, with that of a request for a Recap, which is no request of the Turn. A
// reply that broke off keeps its own time.
func TestAWaitIsNotInTheTimeOfARequest(t *testing.T) {
	at := func(seconds int) core.Header {
		return core.Header{RunID: "run", Turn: 1, Time: time.Unix(int64(seconds), 0)}
	}
	message := func(id models.MessageID) models.Message { return models.Message{ID: id} }
	tr := parseGotato([]core.Event{
		core.TurnStarted{Header: at(0)},
		core.ReplyStarted{Header: at(0), MessageID: "a"},
		core.ModelRetried{Time: time.Unix(1, 0), Attempt: 1, WaitMS: 500_000},
		core.ModelRetried{Header: at(1), Attempt: 1, WaitMS: 43_000},
		core.ModelRetried{Header: at(45), Attempt: 2, WaitMS: 60_000},
		core.TextDelta{Header: at(107), MessageID: "a", Text: "half a"},
		core.ModelRetried{Header: at(108), Attempt: 3, WaitMS: 10_000},
		core.ReplyCutOff{Header: at(108), Message: message("a")},
		core.ReplyStarted{Header: at(108), MessageID: "b"},
		core.TextDelta{Header: at(121), MessageID: "b", Text: "a whole one"},
		core.ReplyEnded{Header: at(125), Message: message("b")},
	})
	var times []float64
	for _, r := range tr.Requests {
		times = append(times, *r.FirstTokenMS/1000, *r.DurationMS/1000)
	}
	if want := []float64{2, 3, 3, 7}; !slices.Equal(times, want) {
		t.Errorf("the seconds to the first token and to the end are %v, want %v", times, want)
	}
	if waited := tr.Process.WaitedSeconds; waited == nil || *waited != 613 {
		t.Errorf("the trial waited %v, want 613 s", waited)
	}
}
