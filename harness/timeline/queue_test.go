package timeline_test

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// waits is a message in the queue that no Client gave a text of, and lost one that
// was dropped from it as its Run ended.
func waits(q *seq, id models.MessageID) core.Event {
	return core.MessageQueued{Header: q.stored(), MessageID: id, Source: core.MessageSourceSteer}
}

func lost(q *seq, id models.MessageID) core.Event {
	return core.MessageDropped{Header: q.stored(), MessageID: id, Source: core.MessageSourceSteer, Why: core.DropWhyRunEnded}
}

// A message that another Agent sent, such as the report of a helper, is not among
// those of the person: it neither waits, nor was dropped or refused.
func TestAMessageOfAnAgentIsNotOfThePerson(t *testing.T) {
	q := newSeq()
	helpers := contract.AgentRequestID("child")
	reports := func(id models.MessageID) core.Event {
		return core.MessageQueued{Header: q.stored(), MessageID: id, Source: core.MessageSourceSteer, RequestID: helpers}
	}
	s := fold([]core.Event{core.RunStarted{Header: q.stored()}, reports("m1"), waits(q, "m2"), reports("m3")})
	if got := s.Queue(); len(got) != 1 || got[0].ID != "m2" {
		t.Errorf("queue = %+v", got)
	}
	refused := core.MessageRejected{Header: q.stored(), MessageID: "m4", Source: core.MessageSourceSteer, Why: core.RejectWhyQueueFull, RequestID: helpers}
	applyAll(s, []core.Event{lost(q, "m1"), refused})
	if got := s.Dropped(); len(got) != 0 {
		t.Errorf("dropped = %+v", got)
	}
}

// The person hears once that a message did not go: one with a text stays until
// they put it away, and one that this Client cannot give back is told of until the
// next Run.
func TestADroppedMessageIsToldOnce(t *testing.T) {
	q := newSeq()
	events := []core.Event{core.RunStarted{Header: q.stored()}, waits(q, "mine"), waits(q, "theirs"), waits(q, "late"), lost(q, "mine"), lost(q, "theirs"), lost(q, "late")}
	s := timeline.New()
	s.NoteQueued("mine", "do Y")
	applyAll(s, events)
	if got := s.Dropped(); len(got) != 3 {
		t.Fatalf("dropped = %+v", got)
	}
	next := core.RunStarted{Header: q.stored()}
	s.Apply(next)
	if got := s.Dropped(); len(got) != 1 || got[0].ID != "mine" {
		t.Errorf("after the next Run began, dropped = %+v", got)
	}
	// The Daemon's answer with the text may come after all of it.
	s.NoteQueued("late", "then Z")
	if got := s.Dropped(); len(got) != 2 || got[1].Text != "then Z" {
		t.Errorf("after the text came, dropped = %+v", got)
	}
	s.PutAwayDropped()
	if got := s.Dropped(); len(got) != 0 {
		t.Errorf("after they were put away, dropped = %+v", got)
	}
	s = timeline.Renew(s)
	applyAll(s, append(events, next, waits(q, "again"), lost(q, "again")))
	if got := s.Dropped(); len(got) != 1 || got[0].ID != "again" {
		t.Errorf("read again from the first Event on, dropped = %+v", got)
	}
}
