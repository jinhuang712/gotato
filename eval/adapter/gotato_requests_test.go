package adapter

import (
	"slices"
	"testing"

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
