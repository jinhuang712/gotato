package window

import (
	"errors"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// errCut is an answer that never came.
var errCut = errors.New("client: POST: unexpected EOF")

const unknownLine = "It is not known whether the message arrived."

// headAt is the header of the nth stored Event of a Run of s1.
func headAt(run models.RunID, n uint64) core.Header {
	h := core.NewHeader("s1", run, 0)
	h.Number = n
	return h
}

// opened opens s1, which rests.
func (r *rig) opened(t *testing.T) {
	t.Helper()
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	cv := r.app.convs.byID["s1"]
	r.until("s1 is read", func() bool { return cv.read.Peek() })
}

// lastRequest is the request the last message or prompt was sent with.
func (r *rig) lastRequest() string {
	r.daemon.mu.Lock()
	defer r.daemon.mu.Unlock()
	if n := len(r.daemon.messages); n > 0 {
		return r.daemon.messages[n-1].RequestID
	}
	return r.daemon.prompts[len(r.daemon.prompts)-1].RequestID
}

// A message whose answer never came may have arrived. The window says so and does
// not put it in the composer, where Enter would send it a second time, and says no
// more of it once the stream shows the Run that it started.
func TestAMessageWithNoAnswer(t *testing.T) {
	r := slowRig(t)
	r.opened(t)
	r.say("do it", 0)
	r.daemon.slow <- errCut
	r.until("the window does not know", func() bool { return r.shows(unknownLine) })
	if got := r.app.draft.Peek(); got != "" || r.shows(failedToSend) {
		t.Errorf("the composer holds %q, and the window shows %q", got, r.tt.Texts())
	}
	r.feed(core.RunStarted{Header: headAt("run-1", 1), RequestID: "of another"})
	if !r.shows(unknownLine) {
		t.Error("the Run of another Client was taken for that of the message")
	}
	r.feed(core.RunStarted{Header: headAt("run-2", 2), RequestID: r.lastRequest()})
	settle(r.tt)
	if r.shows(unknownLine) {
		t.Error("the message arrived, and the window still does not know")
	}
}

// The person can have such a message back.
func TestAMessageWithNoAnswerIsRestored(t *testing.T) {
	r := slowRig(t)
	r.opened(t)
	r.say("do it", 0)
	r.daemon.slow <- errCut
	r.until("the window does not know", func() bool { return r.shows(unknownLine) })
	r.restored("do it")
	if r.shows(unknownLine) {
		t.Error("the line stays after the message came back")
	}
}

// The stream may show the Run before the call fails, and then nothing is said.
func TestAMessageThatArrivedBeforeItsAnswerWasLost(t *testing.T) {
	r := slowRig(t)
	r.opened(t)
	r.say("do it", 0)
	r.pump("the message is sent", func() bool { return r.daemon.count(func() int { return len(r.daemon.prompts) }) == 1 })
	r.feed(core.RunStarted{Header: headAt("run-1", 1), RequestID: r.lastRequest()})
	r.daemon.slow <- errCut
	<-r.app.convs.byID["s1"].lastSent
	r.until("the answer is taken", func() bool { return len(r.app.convs.sends.asked) == 0 })
	if len(r.app.unsent.Peek()) != 0 || r.app.draft.Peek() != "" {
		t.Errorf("the window holds %+v, and the composer %q", r.app.unsent.Peek(), r.app.draft.Peek())
	}
}

// A message that went into a queue starts no Run that could name it, and shows by
// its text as a Run takes it. One with the same text that the Daemon did name is
// not taken for it.
func TestAQueuedMessageWithNoAnswer(t *testing.T) {
	r := slowRig(t)
	r.running()
	r.say("go on", 0)
	r.daemon.slow <- nil
	r.until("the first is queued", func() bool { return r.app.convs.sends.queued["q1"] })
	r.say("go on", 0)
	r.daemon.slow <- errCut
	r.until("the window does not know", func() bool { return r.shows(unknownLine) })
	taken := func(n uint64, id models.MessageID) core.Event {
		message := models.UserMessage("go on")
		message.ID = id
		return core.MessageCommitted{Header: headAt("run-1", n), Message: message, Source: core.MessageSourceSteer}
	}
	r.feed(taken(2, "q1"))
	if !r.shows(unknownLine) {
		t.Error("the first message was taken for the second")
	}
	r.feed(taken(3, "q2"))
	settle(r.tt)
	if r.shows(unknownLine) {
		t.Error("the message arrived, and the window still does not know")
	}
}

// The line over the composer says of several messages which of them were refused.
func TestTheWordsForMessagesWithNoAnswer(t *testing.T) {
	r := newRig(t)
	r.opened(t)
	lost, refused := unsent{session: "s1", text: "a", request: "r"}, unsent{session: "s1", text: "b", why: "Why."}
	for want, all := range map[string][]unsent{
		"It is not known whether these 2 messages arrived.":  {lost, lost},
		"2 messages were not sent, or may not have arrived.": {lost, refused},
		"2 messages were not sent.":                          {refused, refused},
	} {
		r.app.unsent.Set(all)
		if got := r.app.unsentText(); got != want {
			t.Errorf("the line says %q, want %q", got, want)
		}
	}
}

// A message for a Run that is over by the time it arrives starts one of its own,
// with the model and the effort that the person picked, as a prompt does.
func TestAMessageCarriesTheModelThatIsPicked(t *testing.T) {
	r := newRig(t)
	r.running()
	r.say("then this", 0)
	r.until("the message is sent", func() bool { return r.daemon.count(func() int { return len(r.daemon.messages) }) == 1 })
	if m := r.daemon.messages[0]; m.Model != r.app.picker.model() || m.Effort != r.app.picker.effort() || m.Model == "" || m.RequestID == "" {
		t.Errorf("sent %+v, want the model %q and the effort %q", m, r.app.picker.model(), r.app.picker.effort())
	}
}
