package timeline_test

import (
	"encoding/json"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// originAfter folds a Turn whose reply asked for calls and got the result of
// each of results, and returns the origin of the Turn after it.
func originAfter(calls []models.ToolCall, results ...models.ToolCallID) timeline.RequestOrigin {
	q := newSeq()
	events := []core.Event{
		core.RunStarted{Header: q.stored()},
		core.TurnStarted{Header: turnAt(1, q.stored())},
		core.ReplyEnded{Header: turnAt(1, q.stored()), Message: replyMsg("a1", "", "", calls...)},
	}
	for _, id := range results {
		events = append(events, core.ToolResultCommitted{
			Header: turnAt(1, q.stored()), CallID: id, Status: models.ToolResultStatusOK,
			Message: resultMsg("r-"+models.MessageID(id), id, models.ToolResultStatusOK, "ok", nil),
		})
	}
	return fold(append(events, core.TurnStarted{Header: turnAt(2, q.stored())})).Requests()[1].Origin
}

// A result of a call the reply did not make counts, and lends the next Turn
// neither a tool nor a subject: the one after it that the reply made does.
func TestOnlyACallOfTheReplyNamesTheOrigin(t *testing.T) {
	calls := []models.ToolCall{{ID: "c1", ToolID: contract.ToolRead, Arguments: json.RawMessage(`{"path":"/w/a.go"}`)}}
	if got, want := originAfter(calls, "stray"), (timeline.RequestOrigin{ToolResults: 1}); got != want {
		t.Errorf("after a stray result alone: %+v, want %+v", got, want)
	}
	want := timeline.RequestOrigin{ToolID: contract.ToolRead, Subject: "/w/a.go", ToolResults: 2}
	if got := originAfter(calls, "stray", "c1"); got != want {
		t.Errorf("after a stray result and the call's: %+v, want %+v", got, want)
	}
}

// A Turn that a loaded skill feeds names the skill, as the call's line does.
func TestALoadedSkillNamesTheOrigin(t *testing.T) {
	calls := []models.ToolCall{{ID: "c1", ToolID: contract.SkillTool("go"), Arguments: json.RawMessage(`{}`)}}
	want := timeline.RequestOrigin{ToolID: contract.ToolLoadSkill, Subject: "go", ToolResults: 1}
	if got := originAfter(calls, "c1"); got != want {
		t.Errorf("after a skill was loaded: %+v, want %+v", got, want)
	}
}

// What a request used is known as its reply ends, before the tools it asked for
// ran, and stays known when its Turn never ends.
func TestARequestIsCountedAsItsReplyEnds(t *testing.T) {
	q, reply := newSeq(), replyMsg("a1", "Reading.", "", models.ToolCall{ID: "c1", ToolID: contract.ToolRead})
	reply.Usage = models.Usage{InputTokens: 1_000, CacheReadTokens: 800, OutputTokens: 50}
	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.TurnStarted{Header: turnAt(1, q.stored())},
		core.ReplyEnded{Header: turnAt(1, q.stored()), Message: reply},
	})
	if got := s.Requests()[0].Usage; got != reply.Usage {
		t.Errorf("the request used %+v, want %+v", got, reply.Usage)
	}
}
