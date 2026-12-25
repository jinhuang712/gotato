package timeline_test

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

// waits is a message of the person in the queue, waitsSaid any, and lost one that
// was dropped from it for why.
func waits(q *seq, id models.MessageID, text string) core.Event {
	return waitsSaid(q, id, wording.Said{Words: text})
}

func waitsSaid(q *seq, id models.MessageID, said wording.Said) core.Event {
	return core.MessageQueued{Header: q.stored(), Message: messageOf(id, said), Source: core.MessageSourceFollowUp}
}

func lost(q *seq, id models.MessageID, why core.DropWhy) core.Event {
	return core.MessageDropped{Header: q.stored(), MessageID: id, Source: core.MessageSourceFollowUp, Why: why}
}

// wantTexts checks what messages say, in their order.
func wantTexts(t *testing.T, when string, got []timeline.Queued, want ...string) {
	t.Helper()
	texts := make([]string, len(got))
	for i, m := range got {
		texts[i] = m.Text
	}
	if !slices.Equal(texts, want) {
		t.Errorf("%s: %q, want %q", when, texts, want)
	}
}

// A message waits until a Run takes it, it is dropped, or the person takes it
// back. One that was refused never waited, and its sender has the refusal.
func TestQueue(t *testing.T) {
	q := newSeq()
	s := fold([]core.Event{core.RunStarted{Header: q.stored()}, waits(q, "m1", "also do Y"), waits(q, "m2", "then Z"), waits(q, "m3", "and last")})
	wantTexts(t, "three wait", s.Queue(), "also do Y", "then Z", "and last")
	applyAll(s, []core.Event{
		core.MessageCommitted{Header: q.stored(), Message: userMsg("m1", "also do Y"), Source: core.MessageSourceFollowUp},
		lost(q, "m2", core.DropWhyRunEnded),
		core.MessageRejected{Header: q.stored(), MessageID: "m4", Source: core.MessageSourceSteer, Why: core.RejectWhyQueueFull},
	})
	wantTexts(t, "one was taken and one dropped", s.Queue(), "and last")
	wantTexts(t, "one was dropped", s.Dropped(), "then Z")
	if why := s.Dropped()[0].Why; why != core.DropWhyRunEnded {
		t.Errorf("it was dropped for %q", why)
	}
	s.Apply(lost(q, "m3", core.DropWhyWithdrawn))
	wantTexts(t, "the last was taken back", s.Queue())
	wantTexts(t, "the last was taken back", s.Dropped(), "then Z")
	wantKinds(t, s, timeline.ItemUser)
}

// A message has its files while it waits, and once it was dropped, to be sent
// again.
func TestAMessageThatWaitsHasItsFiles(t *testing.T) {
	q := newSeq()
	file := []contract.Attachment{{Label: "File #1", Path: "/tmp/a.txt"}}
	s := fold([]core.Event{waitsSaid(q, "m1", wording.Said{Words: "read [File #1]", Files: file}), waitsSaid(q, "m2", wording.Said{Words: "[File #1]", Files: file})})
	wantTexts(t, "both wait", s.Queue(), "read [File #1]", "[File #1]")
	applyAll(s, []core.Event{lost(q, "m1", core.DropWhyRunEnded), lost(q, "m2", core.DropWhyRunEnded)})
	for _, m := range s.Dropped() {
		if len(m.Files) != 1 || m.Files[0].Path != "/tmp/a.txt" {
			t.Errorf("%q has the files %+v", m.Text, m.Files)
		}
	}
}

// A message that another Agent sent, such as the report of a helper, is not among
// those of the person: it neither waits, nor was dropped.
func TestAMessageOfAnAgentIsNotOfThePerson(t *testing.T) {
	q := newSeq()
	report := waitsSaid(q, "m1", wording.Said{From: &contract.Sender{Kind: contract.SenderHelper, ID: "child", Status: "completed"}, Words: "done"})
	s := fold([]core.Event{report, waits(q, "m2", "mine")})
	wantTexts(t, "both wait", s.Queue(), "mine")
	s.Apply(lost(q, "m1", core.DropWhyRunEnded))
	wantTexts(t, "the report was dropped", s.Dropped())
}

// The person hears of a dropped message until they put it away, also when a Run
// starts right after, and hears of it once.
func TestADroppedMessageIsToldOnce(t *testing.T) {
	q := newSeq()
	events := []core.Event{waits(q, "m1", "do Y"), lost(q, "m1", core.DropWhyRunFailed), core.RunStarted{Header: q.stored()}}
	s := fold(events)
	wantTexts(t, "after the next Run began", s.Dropped(), "do Y")
	s.PutAwayDropped()
	wantTexts(t, "after it was put away", s.Dropped())
	s = timeline.Renew(s)
	applyAll(s, append(events, waits(q, "m2", "do Z"), lost(q, "m2", core.DropWhyRunFailed)))
	s.PutAwayPast()
	wantTexts(t, "read again from the first Event on", s.Dropped(), "do Z")
}

// A Client that reads a conversation from the first Event on is told of what was
// dropped since the last Run began, and of nothing before. A message that the
// Client saw waiting or dropped is news to it however long ago that was.
func TestWhatWasDroppedLongAgoIsNoNews(t *testing.T) {
	q := newSeq()
	seen := []core.Event{waits(q, "m1", "seen waiting"), waits(q, "m2", "seen dropped"), lost(q, "m2", core.DropWhyRunFailed)}
	missed := []core.Event{
		lost(q, "m1", core.DropWhyRunFailed), waits(q, "m3", "missed"), lost(q, "m3", core.DropWhyRunFailed),
		core.RunStarted{Header: q.stored()}, waits(q, "m4", "new"), lost(q, "m4", core.DropWhyWriterGone),
	}
	all := slices.Concat(seen, missed)
	first := fold(all)
	first.PutAwayPast()
	wantTexts(t, "opened for the first time", first.Dropped(), "new")

	again := fold(seen)
	for range 2 { // the stream may begin again before it said anything
		again = timeline.Renew(again)
		wantTexts(t, "nothing was read yet", append(again.Queue(), again.Dropped()...))
	}
	applyAll(again, all)
	again.PutAwayPast()
	wantTexts(t, "opened again", again.Dropped(), "seen dropped", "seen waiting", "new")
}
