package core

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

func TestAbortCancelsTheCurrentRun(t *testing.T) {
	t.Parallel()
	started := make(chan struct{}, 1)
	block := make(chan struct{})
	model := &testModel{started: started, block: block, scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}}
	agent, err := NewSession(context.Background(), WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	controllable := agent
	controllable.Abort() // no active Run: a no-op, not a panic

	done := make(chan error, 1)
	go func() {
		_, runErr := agent.Prompt(context.Background(), models.UserMessage("abort me"))
		done <- runErr
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("Model was not called")
	}
	controllable.Abort()
	select {
	case err := <-done:
		if !models.IsCode(err, models.CodeCanceled) {
			t.Fatalf("aborted Run error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("aborted Run did not return")
	}
	if got := agent.Status(); got != SessionStatusIdle {
		t.Fatalf("status after Abort = %s", got)
	}
}

// An Abort is recorded as AbortRequested before the Run's RunEnded.
func TestAbortIsRecordedBeforeRunEnded(t *testing.T) {
	t.Parallel()
	started := make(chan struct{}, 1)
	block := make(chan struct{})
	model := &testModel{started: started, block: block, scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}}
	agent, err := NewSession(context.Background(), WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	seen := recordAll(t, agent)

	done := make(chan error, 1)
	go func() {
		_, runErr := agent.Prompt(context.Background(), models.UserMessage("abort me"))
		done <- runErr
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("Model was not called")
	}
	agent.Abort()
	if err := <-done; !models.IsCode(err, models.CodeCanceled) {
		t.Fatalf("aborted Run error = %v", err)
	}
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
	started := make(chan struct{}, 1)
	block := make(chan struct{})
	model := &testModel{started: started, block: block, scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}}
	agent, err := NewSession(context.Background(), WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	seen := recordAll(t, agent)

	done := make(chan error, 1)
	go func() {
		_, runErr := agent.Prompt(context.Background(), models.UserMessage("abort me"))
		done <- runErr
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("Model was not called")
	}
	agent.Abort()
	agent.Abort()
	agent.Abort()
	if err := <-done; !models.IsCode(err, models.CodeCanceled) {
		t.Fatalf("aborted Run error = %v", err)
	}
	requests := 0
	for _, event := range seen.events() {
		if event.Kind() == EventKindAbortRequested {
			requests++
		}
	}
	if requests != 1 {
		t.Fatalf("3 Aborts of one Run recorded %d AbortRequested, want 1: %v", requests, seen.kinds())
	}
}

// A Steer and a FollowUp that wait can be taken back, once, and the Run then
// ends without them. An Interrupt cannot, nor a message the Run took.
func TestAWaitingMessageIsWithdrawn(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("a"), finalScript("b")}, started: make(chan int, 4), gate: make(chan struct{}, 4)}
	session, err := NewSession(context.Background(), WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	seen := recordAll(t, session)
	done := make(chan error, 1)
	go func() {
		_, runErr := session.Prompt(context.Background(), models.UserMessage("go"))
		done <- runErr
	}()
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
	if err := <-done; err != nil {
		t.Fatal(err)
	}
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
