package core

import (
	"context"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// A message accepted as the Run ends is taken by the host, in the order it was
// accepted, and runs in the next Run of another Session; one that does not fit
// is returned, and dropQueued reports it.
func TestTakeQueuedKeepsAcceptanceOrderAcrossQueues(t *testing.T) {
	t.Parallel()
	first, err := NewSession(context.Background(), WithModel(&recordingModel{scripts: [][]models.ModelEvent{finalScript("a")}}), withQueueHandoff())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Close(context.Background()) }()
	// Accepted after the Run's last point of taking messages.
	first.run.endingHook = func() {
		for _, send := range []func(context.Context, models.Message) error{first.FollowUp, first.Steer, first.FollowUp} {
			if err := send(context.Background(), models.UserMessage("m")); err != nil {
				t.Error(err)
			}
		}
	}
	seen := recordAll(t, first)
	if _, err := first.Prompt(context.Background(), models.UserMessage("go")); err != nil {
		t.Fatal(err)
	}
	for _, event := range seen.events() {
		if dropped, ok := event.(MessageDropped); ok {
			t.Fatalf("a message was dropped at the end of a completed Run: %+v", dropped)
		}
	}

	left := first.takeQueued()
	if len(left) != 3 || left[0].Source != MessageSourceFollowUp || left[1].Source != MessageSourceSteer || left[2].Source != MessageSourceFollowUp {
		t.Fatalf("takeQueued = %+v, want the three in the order they were accepted", left)
	}
	if again := first.takeQueued(); len(again) != 0 {
		t.Fatalf("takeQueued twice = %d messages", len(again))
	}

	limits := DefaultLimits()
	limits.MaxSteerMessages, limits.MaxFollowUpMessages = 1, 1
	second, err := NewSession(context.Background(), WithModel(&recordingModel{}), WithLimits(limits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = second.Close(context.Background()) }()
	rest := second.requeue(left)
	if len(rest) != 1 || rest[0].Message.ID != left[2].Message.ID {
		t.Fatalf("requeue returned %+v, want only the last message", rest)
	}
	second.dropQueued(rest, "queue_full")
}

func TestContinueAppendsNoUserMessage(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("first"), finalScript("second"), finalScript("third")}}
	agent, err := NewSession(context.Background(), WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()

	if _, err := agent.Prompt(context.Background(), models.UserMessage("hello")); err != nil {
		t.Fatal(err)
	}
	if _, err := agent.Continue(context.Background()); !models.IsCode(err, models.CodeInvalidState) {
		t.Fatalf("Continue after an assistant Message = %v", err)
	}

	if err := agent.FollowUp(context.Background(), models.UserMessage("carry on")); err != nil {
		t.Fatal(err)
	}
	// The follow-up settles inside its own Run, leaving the transcript ending
	// in an assistant Message again, so a second Continue must still refuse.
	if _, err := agent.Prompt(context.Background(), models.UserMessage("more")); err != nil {
		t.Fatal(err)
	}
	if _, err := agent.Continue(context.Background()); !models.IsCode(err, models.CodeInvalidState) {
		t.Fatalf("Continue after a follow-up Run = %v", err)
	}
}

func TestSteerIsConsumedAtTheNextTurnBoundary(t *testing.T) {
	t.Parallel()
	tool := &scriptedTool{}
	model := &recordingModel{
		scripts: [][]models.ModelEvent{toolCallScript(), finalScript("done")},
		started: make(chan int, 8),
		gate:    make(chan struct{}, 8),
	}
	agent, err := NewSession(context.Background(), WithModel(model), WithTools(tool))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	controllable := agent

	done := make(chan RunResult, 1)
	go func() {
		result, runErr := agent.Prompt(context.Background(), models.UserMessage("use tool"))
		if runErr != nil {
			t.Error(runErr)
		}
		done <- result
	}()

	waitForCall(t, model.started, 0)
	if err := controllable.Steer(context.Background(), models.UserMessage("prefer metric units")); err != nil {
		t.Fatal(err)
	}
	// The Steer must not reach the Model call already in flight.
	if containsUserText(model.transcript(0), "prefer metric units") {
		t.Fatal("Steer reached the Model call in flight")
	}
	model.gate <- struct{}{}

	waitForCall(t, model.started, 1)
	if !containsUserText(model.transcript(1), "prefer metric units") {
		t.Fatalf("Steer missing from the next Turn: %+v", model.transcript(1))
	}
	model.gate <- struct{}{}

	select {
	case result := <-done:
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("steered Run did not settle")
	}
	if model.calls() != 2 {
		t.Fatalf("Model calls = %d", model.calls())
	}
}

func TestSteerAtSettlementKeepsTheRunGoing(t *testing.T) {
	t.Parallel()
	model := &recordingModel{
		scripts: [][]models.ModelEvent{finalScript("first"), finalScript("second")},
		started: make(chan int, 8),
		gate:    make(chan struct{}, 8),
	}
	agent, err := NewSession(context.Background(), WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	controllable := agent
	seen := recordAll(t, agent)

	done := make(chan RunResult, 1)
	go func() {
		result, runErr := agent.Prompt(context.Background(), models.UserMessage("hello"))
		if runErr != nil {
			t.Error(runErr)
		}
		done <- result
	}()

	waitForCall(t, model.started, 0)
	if err := controllable.Steer(context.Background(), models.UserMessage("keep going")); err != nil {
		t.Fatal(err)
	}
	model.gate <- struct{}{}
	waitForCall(t, model.started, 1)
	model.gate <- struct{}{}

	var result RunResult
	select {
	case result = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("steered Run did not settle")
	}
	if models.TextOf(*result.FinalMessage) != "second" {
		t.Fatalf("final message = %q", models.TextOf(*result.FinalMessage))
	}

	terminals, steered := 0, 0
	for _, event := range seen.events() {
		switch e := event.(type) {
		case MessageCommitted:
			if e.Source == MessageSourceSteer {
				steered++
			}
		case RunEnded:
			terminals++
		}
	}
	if terminals != 1 || steered != 1 {
		t.Fatalf("terminal events = %d, steer commits = %d", terminals, steered)
	}
}

func TestFollowUpWaitsForSettlement(t *testing.T) {
	t.Parallel()
	tool := &scriptedTool{}
	model := &recordingModel{
		scripts: [][]models.ModelEvent{toolCallScript(), finalScript("done"), finalScript("after follow-up")},
		started: make(chan int, 8),
		gate:    make(chan struct{}, 8),
	}
	agent, err := NewSession(context.Background(), WithModel(model), WithTools(tool))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	controllable := agent

	done := make(chan RunResult, 1)
	go func() {
		result, runErr := agent.Prompt(context.Background(), models.UserMessage("use tool"))
		if runErr != nil {
			t.Error(runErr)
		}
		done <- result
	}()

	waitForCall(t, model.started, 0)
	if err := controllable.FollowUp(context.Background(), models.UserMessage("and then summarize")); err != nil {
		t.Fatal(err)
	}
	model.gate <- struct{}{}

	waitForCall(t, model.started, 1)
	if containsUserText(model.transcript(1), "and then summarize") {
		t.Fatal("FollowUp was consumed at a Turn boundary instead of settlement")
	}
	model.gate <- struct{}{}

	waitForCall(t, model.started, 2)
	if !containsUserText(model.transcript(2), "and then summarize") {
		t.Fatalf("FollowUp missing after settlement: %+v", model.transcript(2))
	}
	model.gate <- struct{}{}

	select {
	case result := <-done:
		if models.TextOf(*result.FinalMessage) != "after follow-up" {
			t.Fatalf("final message = %q", models.TextOf(*result.FinalMessage))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run with a follow-up did not settle")
	}
}

// A Steer and a FollowUp reach the Record as MessageQueued and then
// MessageCommitted, with the source, the same Message ID, and the numbers of
// the Record in order.
func TestSteerAndFollowUpAreQueuedThenCommitted(t *testing.T) {
	t.Parallel()
	tool := &scriptedTool{}
	model := &recordingModel{
		scripts: [][]models.ModelEvent{toolCallScript(), finalScript("done"), finalScript("after follow-up")},
		started: make(chan int, 8),
		gate:    make(chan struct{}, 8),
	}
	agent, err := NewSession(context.Background(), WithModel(model), WithTools(tool))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	seen := recordAll(t, agent)

	done := make(chan error, 1)
	go func() {
		_, runErr := agent.Prompt(context.Background(), models.UserMessage("use tool"))
		done <- runErr
	}()
	waitForCall(t, model.started, 0)
	if err := agent.Steer(context.Background(), models.UserMessage("prefer metric units")); err != nil {
		t.Fatal(err)
	}
	if err := agent.FollowUp(context.Background(), models.UserMessage("and then summarize")); err != nil {
		t.Fatal(err)
	}
	model.gate <- struct{}{}
	waitForCall(t, model.started, 1)
	model.gate <- struct{}{}
	waitForCall(t, model.started, 2)
	model.gate <- struct{}{}
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	events := seen.events()
	for _, want := range []struct {
		source MessageSource
		text   string
	}{{MessageSourceSteer, "prefer metric units"}, {MessageSourceFollowUp, "and then summarize"}} {
		var queued *MessageQueued
		var committed *MessageCommitted
		queuedAt, committedAt := -1, -1
		for i, event := range events {
			switch e := event.(type) {
			case MessageQueued:
				if e.Source == want.source {
					queued, queuedAt = &e, i
				}
			case MessageCommitted:
				if e.Source == want.source {
					committed, committedAt = &e, i
				}
			}
		}
		if queued == nil || committed == nil {
			t.Fatalf("%s: queued %v, committed %v in %v", want.source, queued, committed, seen.kinds())
		}
		if queuedAt > committedAt || queued.Number >= committed.Number {
			t.Fatalf("%s: MessageQueued (#%d at %d) must come before MessageCommitted (#%d at %d)",
				want.source, queued.Number, queuedAt, committed.Number, committedAt)
		}
		if queued.MessageID == "" || queued.MessageID != committed.Message.ID || models.TextOf(committed.Message) != want.text {
			t.Fatalf("%s: queued %+v, committed %+v", want.source, queued, committed)
		}
	}
}
