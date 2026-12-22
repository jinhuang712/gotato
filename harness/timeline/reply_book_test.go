package timeline_test

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// A reply that ended takes nothing more: what comes late for it makes no Item,
// changes none and leaves the Run waiting for the model.
func TestAReplyThatEndedTakesNothingMore(t *testing.T) {
	q := newSeq()
	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "Done"},
		core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "Done", "")},
	})
	before := snapshot(s)
	for _, late := range []core.Event{
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: " and more"},
		core.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "a thought"},
		core.ToolCallOpened{Header: q.delta(), MessageID: "a1", CallID: "c1"},
		core.ReplyPartKept{Header: q.stored(), MessageID: "a1", Text: "Done and much more", Reasoning: "a thought"},
	} {
		s.Apply(late)
		if after := snapshot(s); len(after) != len(before) || !itemEqual(after[0], before[0]) {
			t.Errorf("after a late %s the items are %+v, want %+v", late.Kind(), after, before)
		}
		if got := s.Run().Activity; got != timeline.ActivityWaitingModel {
			t.Errorf("after a late %s the Run is %s, want %s", late.Kind(), got, timeline.ActivityWaitingModel)
		}
	}
}

// A reply that starts ends the one before, which got no end of its own.
func TestAReplyThatStartsEndsTheOneBefore(t *testing.T) {
	q := newSeq()
	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "Half"},
		core.ReplyStarted{Header: q.stored(), MessageID: "a2"},
	})
	if first := s.Items()[0]; first.Streaming || first.Text != "Half" {
		t.Errorf("the first reply is %+v, want it ended with its text", first)
	}
	if got := s.Run().Activity; got != timeline.ActivityWaitingModel {
		t.Errorf("before the second says anything the Run is %s, want %s", got, timeline.ActivityWaitingModel)
	}
}
