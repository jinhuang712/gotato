package host_test

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

func TestMessageEventsReachTheInstanceStream(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := newStagedModel(false, "first", "second")
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", model)
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	sub, err := runner.SubscribeInstance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seen := testkit.RecordSubscription(sub)

	done := startRun(t, runner, s.ID, "hello")
	waitCall(t, model, 0)
	if _, err := runner.Send(ctx, host.MessageRequest{SessionID: s.ID, Text: "steer"}); err != nil {
		t.Fatal(err)
	}
	close(model.release[0])
	waitCall(t, model, 1)
	close(model.release[1])
	settled(t, done)

	for _, kind := range []core.EventKind{core.EventKindMessageQueued, core.EventKindMessageCommitted} {
		// The Instance stream is delivered after the Run settles.
		seen.Wait(testkit.HangLimit, func(event core.Event) bool { return event.Kind() == kind })
		if len(seen.OfKind(kind)) == 0 {
			t.Fatalf("the Instance stream carried no %s; got %v", kind, seen.Kinds())
		}
	}
}

// A message that a Run's live Session accepted is never lost without a word:
// each ends as committed or dropped, also when it arrives as the Run ends.
func TestEveryQueuedMessageIsCommittedOrDropped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", testkit.EchoModel{})
	for i := range 30 {
		s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
		done := startRun(t, runner, s.ID, "hello")
		var senders sync.WaitGroup
		for range 4 {
			senders.Go(func() {
				// A message sent after the Run ended starts a Run of its own.
				if _, err := runner.Send(ctx, host.MessageRequest{SessionID: s.ID, Text: "steer"}); err != nil && !models.IsCode(err, models.CodeBusy) {
					t.Errorf("Send: %v", err)
				}
			})
		}
		senders.Wait()
		settled(t, done)
		// A message queued as the Run settled runs in a Run that follows it.
		testkit.Eventually(t, "every Run to end", func() bool { return runner.ActiveRuns() == 0 })
		events, err := runner.Events(ctx, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		ended := map[models.MessageID]bool{}
		var queued []models.MessageID
		for _, event := range events {
			switch e := event.(type) {
			case core.MessageQueued:
				queued = append(queued, e.Message.ID)
			case core.MessageCommitted:
				ended[e.Message.ID] = true
			case core.MessageDropped:
				ended[e.MessageID] = true
			}
		}
		for _, id := range queued {
			if !ended[id] {
				t.Fatalf("iteration %d: message %s was queued and neither committed nor dropped", i, id)
			}
		}
	}
}

// A message answered "queued" is in the Record as message_queued. When the
// writer that took it dies before it commits, the Instance that takes the
// Session over must say what became of it: message_dropped with the reason
// writer_gone, so the Record never keeps an accepted message that nothing
// resolves. Its text can be read there, and the Context does not hold it.
func TestQueuedMessageOfADeadWriterIsDroppedOnTakeover(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := testkit.MemStore()
	block := make(chan struct{})
	model := testkit.NewFakeModel(testkit.Text("slow"))
	model.Block = block
	a := instanceRunner(t, store, "instance-a", model, steadyLiveness)
	b := instanceRunner(t, store, "instance-b", testkit.EchoModel{}, steadyLiveness)
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = a.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "first"})
	}()
	testkit.Eventually(t, "a model call", func() bool { return model.Calls() > 0 })
	sent, err := a.Send(ctx, host.MessageRequest{SessionID: s.ID, Text: "steer"})
	if err != nil || !sent.Queued {
		t.Fatalf("Send = %+v, %v; want queued", sent, err)
	}

	// The writer dies: its row is gone, and its Run writes nothing more.
	if err := a.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "second"}); err != nil {
		t.Fatal(err)
	}
	close(block)
	<-done

	events, err := b.Events(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	var queued, resolved bool
	for _, event := range events {
		switch e := event.(type) {
		case core.MessageQueued:
			queued = queued || string(e.Message.ID) == sent.MessageID && models.TextOf(e.Message) == "steer"
		case core.MessageCommitted:
			resolved = resolved || string(e.Message.ID) == sent.MessageID
		case core.MessageDropped:
			if string(e.MessageID) == sent.MessageID {
				resolved = true
				if e.Why != "writer_gone" {
					t.Fatalf("message_dropped why = %q, want writer_gone", e.Why)
				}
			}
		}
	}
	if !queued {
		t.Fatal("the Record has no message_queued for the 202 the sender holds")
	}
	if !resolved {
		t.Fatal("the message_queued of a dead writer is never resolved: no message_committed, no message_dropped")
	}
	if slices.Contains(texts(viewOf(t, store, s.ID).Messages()), "steer") {
		t.Error("a message that no Run committed is in the Context")
	}
}
