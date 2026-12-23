package core

import (
	"context"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// runInItsModelCall is a Session whose Run waits in a model call that only its
// end stops.
func runInItsModelCall(t *testing.T) (s *Session, seen *recorder, done <-chan promptResponse) {
	t.Helper()
	model := &testModel{started: make(chan struct{}, 1), block: make(chan struct{})}
	s = newSearchSession(t, model)
	seen = recordAll(t, s)
	done = goPrompt(context.Background(), s, "abort me")
	<-model.started
	return s, seen, done
}

// canceled waits for a Run that an Abort ended.
func canceled(t *testing.T, done <-chan promptResponse) {
	t.Helper()
	if run := awaitRun(t, done); !models.IsCode(run.err, models.CodeCanceled) {
		t.Fatalf("aborted Run error = %v", run.err)
	}
}

func TestAbortCancelsTheCurrentRun(t *testing.T) {
	t.Parallel()
	newSearchSession(t, &testModel{}).Abort() // no active Run: a no-op, not a panic
	s, _, done := runInItsModelCall(t)
	s.Abort()
	canceled(t, done)
	if got := s.Status(); got != SessionStatusIdle {
		t.Fatalf("status after Abort = %s", got)
	}
}

// An Abort is recorded as AbortRequested before the Run's RunEnded.
func TestAbortIsRecordedBeforeRunEnded(t *testing.T) {
	t.Parallel()
	s, seen, done := runInItsModelCall(t)
	s.Abort()
	canceled(t, done)
	events := seen.events()
	kinds := kindsOf(events)
	abortAt, endAt := slices.Index(kinds, EventKindAbortRequested), slices.Index(kinds, EventKindRunEnded)
	if abortAt < 0 || endAt < 0 || abortAt > endAt {
		t.Fatalf("AbortRequested at %d, RunEnded at %d in %v", abortAt, endAt, seen.kinds())
	}
	if events[abortAt].Head().RunID != events[endAt].Head().RunID || events[abortAt].Head().RunID == "" {
		t.Fatalf("AbortRequested names Run %q, RunEnded Run %q", events[abortAt].Head().RunID, events[endAt].Head().RunID)
	}
	ended, ok := events[endAt].(RunEnded)
	if !ok {
		t.Fatalf("events[endAt] = %T, want RunEnded", events[endAt])
	}
	if ended.Status != RunStatusCanceled {
		t.Fatalf("RunEnded = %+v", ended)
	}
}

// One stop of a Run is one fact: a Run that is asked to stop three times
// records one AbortRequested.
func TestASecondAbortOfARunIsNotRecorded(t *testing.T) {
	t.Parallel()
	s, seen, done := runInItsModelCall(t)
	s.Abort()
	s.Abort()
	s.Abort()
	canceled(t, done)
	if requests := countKind(seen.kinds(), EventKindAbortRequested); requests != 1 {
		t.Fatalf("3 Aborts of one Run recorded %d AbortRequested, want 1: %v", requests, seen.kinds())
	}
}

// A Steer and a FollowUp that wait can be taken back, once, and the Run then
// ends without them. An Interrupt cannot, nor a message the Run took.
func TestAWaitingMessageIsWithdrawn(t *testing.T) {
	t.Parallel()
	model := heldModel(finalScript("a"), finalScript("b"))
	session := newSearchSession(t, model)
	seen := recordAll(t, session)
	done := goPrompt(context.Background(), session, "go")
	waitForCall(t, model.started, 0)
	send := func(id models.MessageID, how func(context.Context, models.Message) error) {
		message := models.UserMessage(string(id))
		message.ID = id
		if err := how(context.Background(), message); err != nil {
			t.Fatal(err)
		}
	}
	send("steer", session.Steer)
	send("kept", session.Steer)
	send("follow", session.FollowUp)
	for _, id := range []models.MessageID{"steer", "follow"} {
		if message, err := session.withdraw(id); err != nil || models.TextOf(message) != string(id) {
			t.Errorf("withdraw(%s) = %+v, %v", id, message, err)
		}
		if _, err := session.withdraw(id); !models.IsCode(err, models.CodeInvalidState) {
			t.Errorf("a second withdraw(%s) = %v, want invalid_state", id, err)
		}
	}
	model.gate <- struct{}{}
	waitForCall(t, model.started, 1)
	if _, err := session.withdraw("kept"); !models.IsCode(err, models.CodeInvalidState) {
		t.Errorf("withdraw of a message the Run took = %v, want invalid_state", err)
	}
	model.gate <- struct{}{}
	completed(t, done)
	dropped := map[models.MessageID]string{}
	for _, event := range seen.events() {
		if e, ok := event.(MessageDropped); ok {
			dropped[e.MessageID] = string(e.Why)
		}
	}
	if len(dropped) != 2 || dropped["steer"] != "withdrawn" || dropped["follow"] != "withdrawn" {
		t.Errorf("dropped %v", dropped)
	}
}

// An Interrupt that waits stays, since the Run whose model call it cut goes on
// only while it does.
func TestAnInterruptIsNotWithdrawn(t *testing.T) {
	t.Parallel()
	q := &controlQueue{}
	q.limitTo(Limits{MaxSteerMessages: 1, MaxFollowUpMessages: 1, MaxNotices: 1})
	message := models.UserMessage("now")
	message.ID = "now"
	if !q.put(control{message: message, source: MessageSourceInterrupt}, kindSteer) {
		t.Fatal("no room")
	}
	if _, ok := q.withdraw("now"); ok || !q.interrupting() {
		t.Error("the Interrupt was withdrawn")
	}
}
