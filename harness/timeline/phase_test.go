package timeline_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

const (
	commentary = models.TextPhaseCommentary
	answer     = models.TextPhaseAnswer
)

// told writes each Item of what the model thought and said as its kind, its
// phase, whether it streams, and its text.
func told(s *timeline.State) []string {
	var out []string
	for _, it := range s.Items() {
		if it.Kind == timeline.ItemReply || it.Kind == timeline.ItemThinking {
			out = append(out, fmt.Sprintf("%s %s %t %s", it.Kind, it.Phase, it.Streaming, it.Text))
		}
	}
	return out
}

func wantTold(t *testing.T, s *timeline.State, want ...string) {
	t.Helper()
	if got := told(s); !slices.Equal(got, want) {
		t.Fatalf("told\n%q, want\n%q", got, want)
	}
}

// A text with no phase of its own is nothing yet while it streams: a tool call
// the model begins makes it commentary, and a reply that ends with none the
// answer.
func TestTextWithNoPhaseIsToldByItsReply(t *testing.T) {
	q := newSeq()
	s := timeline.New()
	c := call(t, "c1", contract.ToolBash, contract.BashArgs{Command: "ls"})
	s.Apply(core.RunStarted{Header: q.stored()})
	s.Apply(core.ReplyStarted{Header: q.stored(), MessageID: "a1"})
	s.Apply(core.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "hmm"})
	wantTold(t, s, "thinking  true hmm")
	s.Apply(core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "I look."})
	wantTold(t, s, "thinking  false hmm", "reply  true I look.")
	s.Apply(core.ToolCallOpened{Header: q.delta(), MessageID: "a1", CallID: "c1", ToolID: contract.ToolBash})
	wantTold(t, s, "thinking  false hmm", "reply commentary false I look.")
	if got := s.Run().Activity; got != timeline.ActivityStreamingReply {
		t.Errorf("activity while the call is written = %s", got)
	}
	s.Apply(core.ReplyEnded{Header: q.stored(), Message: replyMsg("a1", "I look.", "hmm", c)})
	s.Apply(core.TextDelta{Header: q.delta(), MessageID: "a2", Text: "Done."})
	s.Apply(core.ReplyEnded{Header: q.stored(), Message: replyMsg("a2", "Done.", "")})
	wantTold(t, s, "thinking  false hmm", "reply commentary false I look.", "reply answer false Done.")
}

// A phase the provider gives is known from the first delta. Each stretch of
// one phase is an Item of its own, the notes a provider keeps with the
// reasoning among them, and a Client that replays the stored Events alone
// makes the same Items.
func TestEachPhaseIsAnItemOfItsOwn(t *testing.T) {
	q := newSeq()
	message := models.Message{ID: "a1", Role: models.RoleAssistant, Parts: []models.ContentPart{
		{Kind: models.ContentKindReasoning, Text: "hmm"},
		{Kind: models.ContentKindReasoning, Text: "Found it.", Phase: commentary},
		{Kind: models.ContentKindReasoning, Text: "I fix it.", Phase: commentary},
		{Kind: models.ContentKindText, Text: "Fixed.", Phase: answer},
	}}
	events := []core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "hmm"},
		core.ReasoningDelta{Header: q.delta(), MessageID: "a1", Text: "Found it.", Phase: commentary},
		core.ReplyPartKept{Header: q.stored(), MessageID: "a1", Reasoning: "hmm"},
		core.ReplyPartKept{Header: q.stored(), MessageID: "a1", Reasoning: "Found it.", Phase: commentary},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "Fixed.", Phase: answer},
		core.ReplyPartKept{Header: q.stored(), MessageID: "a1", Text: "Fixed.", Phase: answer},
	}
	live, again := fold(events), fold(storedOnly(events))
	for _, s := range []*timeline.State{live, again} {
		wantTold(t, s, "thinking  false hmm", "reply commentary false Found it.", "reply answer true Fixed.")
		s.Apply(core.ReplyEnded{Header: q.stored(), Message: message})
		wantTold(t, s, "thinking  false hmm", "reply commentary false Found it.\n\nI fix it.", "reply answer false Fixed.")
	}
	fresh := fold([]core.Event{core.ReplyEnded{Header: q.stored(), Message: message}})
	if !slices.Equal(ids(live.Items()), ids(again.Items())) || !slices.Equal(ids(live.Items()), ids(fresh.Items())) {
		t.Errorf("IDs live %v, reattached %v, replayed %v", ids(live.Items()), ids(again.Items()), ids(fresh.Items()))
	}
}

// A provider may name the phase of a text only once it is whole, and the text
// after it is then another.
func TestAPhaseNamedAfterItsText(t *testing.T) {
	q := newSeq()
	s := fold([]core.Event{
		core.ReplyStarted{Header: q.stored(), MessageID: "a1"},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "Looking."},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Phase: commentary},
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "Fixed."},
	})
	wantTold(t, s, "reply commentary false Looking.", "reply  true Fixed.")
}

// A reply that was cut off says nothing of what its text was to be.
func TestACutOffTextHasNoPhase(t *testing.T) {
	q := newSeq()
	cut := replyMsg("a1", "I will", "")
	cut.StopReason = models.StopReasonCutOff
	s := fold([]core.Event{
		core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "I will"},
		core.ToolCallOpened{Header: q.delta(), MessageID: "a1", CallID: "c1"},
		core.ReplyCutOff{Header: q.stored(), Message: cut},
	})
	wantTold(t, s, "reply  false I will")
}

// An Item says whether its provider gave the phase, as it streams and once it
// is replayed: one worked out from what followed the text has no label.
func TestAnItemSaysWhetherItsProviderGaveThePhase(t *testing.T) {
	for _, phase := range []models.TextPhase{"", answer} {
		q := newSeq()
		live, replayed := timeline.New(), timeline.New()
		live.Apply(core.TextDelta{Header: q.delta(), MessageID: "a1", Text: "Done.", Phase: phase})
		done := models.ContentPart{Kind: models.ContentKindText, Text: "Done.", Phase: phase}
		ended := core.ReplyEnded{Header: q.stored(), Message: models.Message{ID: "a1", Role: models.RoleAssistant, Parts: []models.ContentPart{done}}}
		want := phase != ""
		if got := live.Items()[0].Labeled; got != want {
			t.Errorf("phase %q: labeled %t as it streams, want %t", phase, got, want)
		}
		for _, s := range []*timeline.State{live, replayed} {
			s.Apply(ended)
			if it := s.Items()[0]; it.Phase != answer || it.Labeled != want {
				t.Errorf("phase %q: the Item is %s and labeled %t, want the answer and %t", phase, it.Phase, it.Labeled, want)
			}
		}
	}
}
