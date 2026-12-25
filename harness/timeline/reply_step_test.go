package timeline_test

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// What the model thinks between two of its calls stands between them, with the
// time it took alone, for a Client that saw the reply as it streamed, for one
// that joined in the middle and for one that reads it later.
func TestThinkingBetweenTwoCallsStandsBetweenThem(t *testing.T) {
	q := newSeq()
	message := models.Message{ID: "a1", Role: models.RoleAssistant, Parts: []models.ContentPart{
		{Kind: models.ContentKindReasoning, Text: "hmm"},
		{Kind: models.ContentKindReasoning, Text: "and then", AfterCalls: 1},
		{Kind: models.ContentKindText, Text: "Now where.", AfterCalls: 1},
	}}
	for _, id := range []models.ToolCallID{"c1", "c2"} {
		message.ToolCalls = append(message.ToolCalls, call(t, id, contract.ToolBash, contract.BashArgs{Command: "ls"}))
	}
	streamed := []core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "hmm"},
		core.ToolCallOpened{Header: q.delta(), MessageID: "a1", CallID: "c1", ToolID: contract.ToolBash},
		core.ReplyPartKept{Header: q.stored(), MessageID: "a1", Reasoning: "hmm"},
		core.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "and then", AfterCalls: 1},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "Now where.", AfterCalls: 1},
		core.ReplyPartKept{Header: q.stored(), MessageID: "a1", Reasoning: "and then", Text: "Now where.", AfterCalls: 1},
	}
	live, again, fresh := fold(streamed), fold(storedOnly(streamed)), timeline.New()
	for _, s := range []*timeline.State{live, again} {
		wantTold(t, s, "thinking  false hmm", "thinking  false and then", "reply commentary true Now where.")
	}
	want := []string{"thinking:a1 hmm", "tool:c1 ", "thinking:a1#2 and then", "reply:a1 Now where.", "tool:c2 "}
	ended := core.ReplyEnded{Header: q.stored(), Message: message}
	for name, s := range map[string]*timeline.State{"live": live, "reattached": again, "replayed": fresh} {
		s.Apply(ended)
		if got := order(s); !slices.Equal(got, want) {
			t.Errorf("%s: the Items are %q, want %q", name, got, want)
		}
	}
	if second := live.Items()[2]; second.Elapsed != tick {
		t.Errorf("the second thinking took %v, want the %v of its own", second.Elapsed, tick)
	}
}

// The Message of a reply that was cut off holds its text alone. The notes the
// person read stay beside it.
func TestACutOffReplyKeepsItsNotes(t *testing.T) {
	q := newSeq()
	events := []core.Event{
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "Found it.", Phase: commentary},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "I fix "},
		core.ReplyPartKept{Header: q.stored(), MessageID: "a1", Reasoning: "Found it.", Phase: commentary},
		core.ReplyPartKept{Header: q.stored(), MessageID: "a1", Text: "I fix "},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "it"},
	}
	cut := replyMsg("a1", "I fix it", "")
	cut.StopReason = models.StopReasonCutOff
	for name, s := range map[string]*timeline.State{"live": fold(events), "reattached": fold(storedOnly(events))} {
		s.Apply(core.ReplyCutOff{Header: q.stored(), Message: cut})
		if got := order(s); !slices.Equal(got, []string{"reply:a1 Found it.", "reply:a1#2 I fix it"}) || !s.Items()[0].CutOff {
			t.Errorf("%s: the Items are %q, want the note and the text, both cut off", name, got)
		}
	}
}
