package core

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// A canceled Run still drops what is queued, as before.
func TestACanceledRunStillDropsItsQueue(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}, started: make(chan int, 4), gate: make(chan struct{}, 4)}
	waits := &inbox{}
	session, err := NewSession(context.Background(), WithModel(model), withInbox(waits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	done := make(chan error, 1)
	go func() {
		_, runErr := session.Prompt(context.Background(), models.UserMessage("cancel me"))
		done <- runErr
	}()
	waitForCall(t, model.started, 0)
	if err := session.FollowUp(context.Background(), models.UserMessage("leftover")); err != nil {
		t.Fatal(err)
	}
	session.Abort()
	model.gate <- struct{}{}
	if err := <-done; !models.IsCode(err, models.CodeCanceled) {
		t.Fatalf("the aborted Run ended with %v, want canceled", err)
	}
	if left := waits.Empty(); len(left) != 0 {
		t.Fatalf("a canceled Run left %d messages for the host", len(left))
	}
}

// A message queued while a Run fails is kept for the host, which decides
// whether another Run takes it.
func TestAFailedRunKeepsItsQueueForTheHost(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{{{Kind: "unknown"}}}, started: make(chan int, 4), gate: make(chan struct{}, 4)}
	waits := &inbox{}
	session, err := NewSession(context.Background(), WithModel(model), withInbox(waits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	seen := recordAll(t, session)
	done := make(chan error, 1)
	go func() {
		_, runErr := session.Prompt(context.Background(), models.UserMessage("fail"))
		done <- runErr
	}()
	// The model sends an event the Loop cannot read, so the Run fails.
	waitForCall(t, model.started, 0)
	if err := session.FollowUp(context.Background(), models.UserMessage("kept")); err != nil {
		t.Fatal(err)
	}
	model.gate <- struct{}{}
	if err := <-done; err == nil {
		t.Fatal("the Run did not fail")
	}
	left := waits.Empty()
	if len(left) != 1 || models.TextOf(left[0].Message) != "kept" {
		t.Fatalf("the inbox holds %+v, want the queued message", left)
	}
	for _, event := range seen.events() {
		if _, ok := event.(MessageDropped); ok {
			t.Fatal("the message was dropped though the host could take it")
		}
	}
}

func TestControlBuffersAreBounded(t *testing.T) {
	t.Parallel()
	limits := DefaultLimits()
	limits.MaxFollowUpMessages = 1
	limits.MaxSteerMessages = 1
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
	agent, err := NewSession(context.Background(), WithModel(model), WithLimits(limits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	controllable := agent

	if err := controllable.FollowUp(context.Background(), models.UserMessage("one")); err != nil {
		t.Fatal(err)
	}
	if err := controllable.FollowUp(context.Background(), models.UserMessage("two")); !models.IsCode(err, models.CodeLimitExceeded) {
		t.Fatalf("full follow-up buffer = %v", err)
	}
	if err := controllable.Steer(context.Background(), models.UserMessage("one")); err != nil {
		t.Fatal(err)
	}
	if err := controllable.Steer(context.Background(), models.UserMessage("nope")); !models.IsCode(err, models.CodeLimitExceeded) {
		t.Fatalf("full Steer buffer = %v", err)
	}
	if err := controllable.Steer(context.Background(), models.Message{Role: models.RoleAssistant}); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("non-user control message = %v", err)
	}
}

func TestControlCommandsRejectedAfterClose(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
	agent, err := NewSession(context.Background(), WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	controllable := agent
	if err := agent.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := controllable.Steer(context.Background(), models.UserMessage("late")); !models.IsCode(err, models.CodeSessionClosed) {
		t.Fatalf("Steer after Close = %v", err)
	}
	if err := controllable.FollowUp(context.Background(), models.UserMessage("late")); !models.IsCode(err, models.CodeSessionClosed) {
		t.Fatalf("FollowUp after Close = %v", err)
	}
	if _, err := controllable.Continue(context.Background()); !models.IsCode(err, models.CodeSessionClosed) {
		t.Fatalf("Continue after Close = %v", err)
	}
}

func TestControlMessagesDoNotSurviveAFailedRun(t *testing.T) {
	t.Parallel()
	model := &recordingModel{
		scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}, finalScript("second")},
		started: make(chan int, 8),
		gate:    make(chan struct{}, 8),
	}
	agent, err := NewSession(context.Background(), WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	controllable := agent

	done := make(chan error, 1)
	go func() {
		_, runErr := agent.Prompt(context.Background(), models.UserMessage("cancel me"))
		done <- runErr
	}()
	waitForCall(t, model.started, 0)
	if err := controllable.FollowUp(context.Background(), models.UserMessage("leftover")); err != nil {
		t.Fatal(err)
	}
	controllable.Abort()
	model.gate <- struct{}{}
	select {
	case err := <-done:
		if !models.IsCode(err, models.CodeCanceled) {
			t.Fatalf("aborted Run error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("aborted Run did not return")
	}

	model.gate <- struct{}{}
	if _, err := agent.Prompt(context.Background(), models.UserMessage("fresh")); err != nil {
		t.Fatal(err)
	}
	for call := 1; call < model.calls(); call++ {
		if containsUserText(model.transcript(call), "leftover") {
			t.Fatalf("control message survived the failed Run: %+v", model.transcript(call))
		}
	}
}

// A control message still queued when the Run ends is dropped, and the Record
// says so before the RunEnded.
func TestLeftoverControlMessageIsDropped(t *testing.T) {
	t.Parallel()
	model := &recordingModel{
		scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}},
		started: make(chan int, 8),
		gate:    make(chan struct{}, 8),
	}
	agent, err := NewSession(context.Background(), WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	seen := recordAll(t, agent)

	done := make(chan error, 1)
	go func() {
		_, runErr := agent.Prompt(context.Background(), models.UserMessage("cancel me"))
		done <- runErr
	}()
	waitForCall(t, model.started, 0)
	if err := agent.FollowUp(context.Background(), models.UserMessage("leftover")); err != nil {
		t.Fatal(err)
	}
	agent.Abort()
	model.gate <- struct{}{}
	if err := <-done; !models.IsCode(err, models.CodeCanceled) {
		t.Fatalf("aborted Run error = %v", err)
	}

	events := seen.events()
	var queued *MessageQueued
	var dropped *MessageDropped
	for _, event := range events {
		switch e := event.(type) {
		case MessageQueued:
			queued = &e
		case MessageDropped:
			dropped = &e
		case MessageCommitted:
			if e.Source != MessageSourcePrompt {
				t.Fatalf("a dropped message was committed: %+v", e)
			}
		}
	}
	if queued == nil || dropped == nil {
		t.Fatalf("queued %v, dropped %v in %v", queued, dropped, seen.kinds())
	}
	if dropped.MessageID != queued.MessageID || dropped.Source != MessageSourceFollowUp || dropped.Why != "run_ended" {
		t.Fatalf("MessageDropped = %+v for %+v", dropped, queued)
	}
	kinds := kindsOf(events)
	if droppedAt, endAt := slices.Index(kinds, EventKindMessageDropped), slices.Index(kinds, EventKindRunEnded); droppedAt < 0 || droppedAt > endAt {
		t.Fatalf("MessageDropped must come before RunEnded: %v", seen.kinds())
	}
}

// A full queue produces a MessageRejected and a limit_exceeded error.
func TestFullQueueRejectsWithAnEvent(t *testing.T) {
	t.Parallel()
	limits := DefaultLimits()
	limits.MaxFollowUpMessages = 1
	limits.MaxSteerMessages = 1
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
	agent, err := NewSession(context.Background(), WithModel(model), WithLimits(limits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	seen := recordAll(t, agent)

	if err := agent.FollowUp(context.Background(), models.UserMessage("one")); err != nil {
		t.Fatal(err)
	}
	if err := agent.FollowUp(context.Background(), models.UserMessage("two")); !models.IsCode(err, models.CodeLimitExceeded) {
		t.Fatalf("full follow-up queue = %v", err)
	}
	if err := agent.Steer(context.Background(), models.UserMessage("one")); err != nil {
		t.Fatal(err)
	}
	if err := agent.Steer(context.Background(), models.UserMessage("nope")); !models.IsCode(err, models.CodeLimitExceeded) {
		t.Fatalf("full Steer queue = %v", err)
	}
	var rejected []MessageRejected
	queued := 0
	for _, event := range seen.events() {
		switch e := event.(type) {
		case MessageRejected:
			rejected = append(rejected, e)
		case MessageQueued:
			queued++
		}
	}
	if queued != 2 || len(rejected) != 2 {
		t.Fatalf("queued %d, rejected %+v in %v", queued, rejected, seen.kinds())
	}
	if rejected[0].Source != MessageSourceFollowUp || rejected[0].Why != "queue_full" ||
		rejected[1].Source != MessageSourceSteer || rejected[1].Why != "queue_full" {
		t.Fatalf("rejections = %+v", rejected)
	}
	for _, event := range rejected {
		if event.MessageID == "" || event.Number == 0 {
			t.Fatalf("MessageRejected is not a stored, identified Event: %+v", event)
		}
	}
}
