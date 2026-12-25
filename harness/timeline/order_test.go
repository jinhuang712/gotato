package timeline_test

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// order writes each Item as its ID and its text.
func order(s *timeline.State) []string {
	var out []string
	for _, it := range s.Items() {
		out = append(out, it.ID+" "+it.Text)
	}
	return out
}

// betweenCalls are the Events of a reply that says something before each of its
// two calls, up to its end, and that end. The model writes an empty line between
// the second and the third call, which says nothing.
func betweenCalls(t *testing.T, q *seq) (streamed []core.Event, ended core.ReplyEnded) {
	t.Helper()
	message := models.Message{ID: "a1", Role: models.RoleAssistant, StopReason: models.StopReasonToolCalls,
		Parts: []models.ContentPart{
			{Kind: models.ContentKindText, Text: "First the log."},
			{Kind: models.ContentKindText, Text: "Now the tests.", AfterCalls: 1},
			{Kind: models.ContentKindText, Text: "\n\n", AfterCalls: 2},
		}}
	for _, id := range []models.ToolCallID{"c1", "c2", "c3"} {
		message.ToolCalls = append(message.ToolCalls, call(t, id, contract.ToolBash, contract.BashArgs{Command: "ls"}))
	}
	return []core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "First the log."},
		core.ToolCallOpened{Header: q.delta(), MessageID: "a1", CallID: "c1", ToolID: contract.ToolBash},
		core.ReplyPartKept{Header: q.stored(), MessageID: "a1", Text: "First the log."},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "Now ", AfterCalls: 1},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "the tests.", AfterCalls: 1},
		core.ReplyPartKept{Header: q.stored(), MessageID: "a1", Text: "Now the tests.", AfterCalls: 1},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "\n\n", AfterCalls: 2},
		core.ReplyPartKept{Header: q.stored(), MessageID: "a1", Text: "\n\n", AfterCalls: 2},
	}, core.ReplyEnded{Header: q.stored(), Message: message}
}

// What the model says between two of its calls stands between them, for a Client
// that saw the reply as it streamed, for one that joined in the middle and for
// one that reads it later.
func TestWordsBetweenTwoCallsStandBetweenThem(t *testing.T) {
	q := newSeq()
	streamed, ended := betweenCalls(t, q)
	live, again, fresh := fold(streamed), fold(storedOnly(streamed)), timeline.New()
	for _, s := range []*timeline.State{live, again} {
		wantTold(t, s, "reply commentary false First the log.", "reply commentary false Now the tests.")
	}
	want := []string{"reply:a1 First the log.", "tool:c1 ", "reply:a1#2 Now the tests.", "tool:c2 ", "tool:c3 "}
	for name, s := range map[string]*timeline.State{"live": live, "reattached": again, "replayed": fresh} {
		s.Apply(ended)
		if got := order(s); !slices.Equal(got, want) {
			t.Errorf("%s: the Items are %q, want %q", name, got, want)
		}
	}
}

// A reply that was cut off keeps none of its calls, so the words around one are
// one text for everyone.
func TestACutOffReplyIsOneText(t *testing.T) {
	q := newSeq()
	streamed, _ := betweenCalls(t, q)
	cut := replyMsg("a1", "First the log.Now the tests.", "")
	cut.StopReason = models.StopReasonCutOff
	for name, s := range map[string]*timeline.State{"live": fold(streamed), "reattached": fold(storedOnly(streamed)), "replayed": timeline.New()} {
		s.Apply(core.ReplyCutOff{Header: q.stored(), Message: cut})
		if got := order(s); !slices.Equal(got, []string{"reply:a1 First the log.Now the tests."}) || !s.Items()[0].CutOff {
			t.Errorf("%s: the Items are %q, want one that was cut off", name, got)
		}
	}
}

// A phase that comes after a call names no text, since the text before the call
// had ended.
func TestAPhaseNamesNoTextBeforeACall(t *testing.T) {
	q := newSeq()
	s := fold([]core.Event{
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "Looking."},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Phase: answer, AfterCalls: 1},
	})
	wantTold(t, s, "reply  true Looking.")
}
