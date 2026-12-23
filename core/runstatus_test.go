package core

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A Model that returns a context error of its own, while nobody canceled the
// Run, has failed: the Run is failed and not canceled, so a host keeps the
// messages that waited for it.
func TestAModelsOwnContextErrorFailsTheRun(t *testing.T) {
	t.Parallel()
	for name, own := range map[string]error{"canceled": context.Canceled, "deadline": context.DeadlineExceeded} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			session, err := NewSession(context.Background(), WithModel(failingModel{err: own}))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = session.Close(context.Background()) }()
			result, err := session.Prompt(context.Background(), models.UserMessage("go"))
			if !models.IsCode(err, models.CodeModelFailure) || result.Status != RunStatusFailed {
				t.Fatalf("status = %s, err = %v; want %s with %s", result.Status, err, RunStatusFailed, models.CodeModelFailure)
			}
		})
	}
}

// stoppingJournal is a ctxJournal whose writes end the caller's ctx when they
// hold an Event of the kind at.
type stoppingJournal struct {
	ctxJournal

	at   EventKind
	stop context.CancelFunc
}

func (j *stoppingJournal) Capabilities() Capabilities { return Capabilities{Journal: j} }

func (j *stoppingJournal) Write(ctx context.Context, events []Event) ([]Event, error) {
	for _, event := range events {
		if event.Kind() == j.at {
			j.stop()
		}
	}
	return j.ctxJournal.Write(ctx, events)
}

// A write that the end of the Run's ctx stopped is the caller's cancellation,
// and not a failure of the store: the code says canceled, as the status does.
func TestAWriteStoppedByTheCallerEndsTheRunCanceled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session, err := NewSession(context.Background(),
		WithModel(&testModel{scripts: [][]models.ModelEvent{finalScript("never")}}),
		WithTranscript(&stoppingJournal{at: EventKindReplyStarted, stop: cancel}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	result, err := session.Prompt(ctx, models.UserMessage("go"))
	if !models.IsCode(err, models.CodeCanceled) || result.Status != RunStatusCanceled {
		t.Fatalf("status = %s, err = %v; want %s", result.Status, err, RunStatusCanceled)
	}
}

// endingStopper ends the Run's ctx and returns the error the ctx gives.
type endingStopper struct{ end context.CancelFunc }

func (s endingStopper) Stop(ctx context.Context, _ TurnSnapshot) (StopDecision, error) {
	s.end()
	return StopDecision{}, ctx.Err()
}

// An Extension that hands on the end of the Run's ctx was stopped with the Run,
// and did not fail.
func TestAnExtensionStoppedWithTheRunEndsItCanceled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session, err := NewSession(context.Background(),
		WithModel(&testModel{scripts: [][]models.ModelEvent{finalScript("done")}}), WithExtension(endingStopper{end: cancel}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	result, err := session.Prompt(ctx, models.UserMessage("go"))
	if !models.IsCode(err, models.CodeCanceled) || result.Status != RunStatusCanceled {
		t.Fatalf("status = %s, err = %v; want %s", result.Status, err, RunStatusCanceled)
	}
}
