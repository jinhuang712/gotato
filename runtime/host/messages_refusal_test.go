package host_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

func TestSendRefusesWhatItCannotUse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", testkit.EchoModel{})
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	for name, request := range map[string]host.MessageRequest{
		"no session": {Text: "hi"},
		"no text":    {SessionID: s.ID, Text: "  "},
		"bad kind":   {SessionID: s.ID, Kind: "shout", Text: "hi"},
	} {
		_, err := runner.Send(ctx, request)
		if !models.IsCode(err, models.CodeInvalidArgument) || !models.NotRun(err) {
			t.Fatalf("%s: Send = %v, want invalid_argument, not run", name, err)
		}
	}
	if _, err := runner.Send(ctx, host.MessageRequest{SessionID: "missing", Text: "hi"}); !models.IsCode(err, models.CodeNotFound) {
		t.Fatalf("Send to a missing Session = %v, want not_found", err)
	}
}

func TestAMessageForARunOnAnotherInstanceIsNotWriter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := testkit.MemStore()
	model := newStagedModel(false, "first", "taken over")
	a := messageRunner(t, store, "instance-a", "http://instance-a.example:8080", model)
	b := messageRunner(t, store, "instance-b", "http://instance-b.example:8080", testkit.EchoModel{})
	s, _ := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})

	done := startRun(t, a, s.ID, "hello")
	waitCall(t, model, 0)

	for _, kind := range []host.MessageKind{host.MessageKindSteer, host.MessageKindFollowUp, host.MessageKindInterrupt} {
		result, err := b.Send(ctx, host.MessageRequest{SessionID: s.ID, Kind: kind, Text: "from b"})
		if !models.IsCode(err, host.CodeNotWriter) || !models.NotRun(err) || !models.Retryable(err) {
			t.Fatalf("%s: Send = %+v, %v; want not_writer, not run, retryable", kind, result, err)
		}
		if address, ok := host.WriterOf(err); !ok || address != "http://instance-a.example:8080" {
			t.Fatalf("%s: writer = %q, %v; want instance-a's address", kind, address, ok)
		}
	}
	// A Stop is a message too.
	if err := b.AbortSession(ctx, s.ID); !models.IsCode(err, host.CodeNotWriter) {
		t.Fatalf("AbortSession on the other instance = %v, want not_writer", err)
	}
	if _, err := b.Withdraw(ctx, s.ID, "any"); !models.IsCode(err, host.CodeNotWriter) {
		t.Fatalf("Withdraw on the other instance = %v, want not_writer", err)
	}

	// The Run is untouched, and the writer takes the message itself.
	if _, err := a.Send(ctx, host.MessageRequest{SessionID: s.ID, Kind: host.MessageKindSteer, Text: "from a"}); err != nil {
		t.Fatal(err)
	}
	close(model.release[0])
	waitCall(t, model, 1)
	close(model.release[1])
	settled(t, done)
	want := []string{"user:hello", "assistant:first", "user:from a", "assistant:taken over"}
	if got := transcriptOf(t, a, s.ID); !equal(got, want) {
		t.Fatalf("transcript = %v, want %v", got, want)
	}

	// With no Run going, the other instance takes the Session over and runs.
	result, err := b.Send(ctx, host.MessageRequest{SessionID: s.ID, Text: "now from b"})
	if err != nil || result.Queued || result.Run == nil || result.Run.Result.Status != core.RunStatusCompleted {
		t.Fatalf("Send with no Run going = %+v, %v; want a new Run on b", result, err)
	}
	if claim := claimOf(t, store, s.ID); !isInstance(claim.Instance, "instance-b") {
		t.Fatalf("claim = %+v, want instance-b", claim)
	}
}

func TestNotWriterWithoutAnAdvertisedAddress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := testkit.MemStore()
	model := newStagedModel(false, "first")
	a := messageRunner(t, store, "instance-a", "", model)
	b := messageRunner(t, store, "instance-b", "", testkit.EchoModel{})
	s, _ := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	done := startRun(t, a, s.ID, "hello")
	waitCall(t, model, 0)

	sub, subErr := b.SubscribeInstance(ctx)
	if subErr != nil {
		t.Fatal(subErr)
	}
	seen := testkit.RecordSubscription(sub)
	_, err := b.Send(ctx, host.MessageRequest{SessionID: s.ID, Text: "from b"})
	// The refusal is an Instance Event of the instance that refused.
	if !seen.Wait(testkit.HangLimit, func(event core.Event) bool {
		rejected, ok := event.(host.RunRejected)
		return ok && rejected.Why == "not_writer"
	}) {
		t.Fatalf("no run_rejected with why not_writer; got %v", seen.Kinds())
	}
	address, ok := host.WriterOf(err)
	if !models.IsCode(err, host.CodeNotWriter) || !ok || address != "" {
		t.Fatalf("Send = %v (writer %q, %v); want not_writer without an address", err, address, ok)
	}
	close(model.release[0])
	settled(t, done)
}

// A message that started a Run which was refused before it ran (the Instance
// is draining) carries no Run in its result.
func TestSendRefusedBeforeItRanHasNoRun(t *testing.T) {
	t.Parallel()
	runner, err := host.New(host.Config{
		Store:    testkit.MemStore(),
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	s, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	result, err := runner.Send(context.Background(), host.MessageRequest{SessionID: s.ID, Text: "hi"})
	if !errors.Is(err, host.ErrDraining) {
		t.Fatalf("Send while draining = %v, want ErrDraining", err)
	}
	if result.Run != nil {
		t.Fatalf("result.Run = %+v, want nil for a Run that did not run", result.Run)
	}
}

// A Session ID that is taken has a code of its own.
func TestSessionExistsHasItsOwnCode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := instanceRunner(t, testkit.MemStore(), "instance-a", testkit.EchoModel{}, steadyLiveness)
	if _, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: "taken"}); err != nil {
		t.Fatal(err)
	}
	_, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: "taken"})
	if !errors.Is(err, host.ErrSessionExists) || !models.IsCode(err, host.CodeAlreadyExists) {
		t.Fatalf("second create = %v, want ErrSessionExists with code already_exists", err)
	}
	if models.IsCode(err, models.CodeInvalidState) {
		t.Fatalf("second create = %v: a taken ID is no longer invalid_state", err)
	}
	if models.IsCode(host.ErrNoRun, host.CodeAlreadyExists) {
		t.Fatal("ErrNoRun has the code of a taken ID")
	}
}

func TestSendQueueOnlyRefusesIdleWithoutStartingARun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := newStagedModel(false, "first", "second")
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", model)
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	// Idle Session: QueueOnly returns ErrNoRun and starts no Run.
	res, err := runner.Send(ctx, host.MessageRequest{SessionID: s.ID, Kind: host.MessageKindSteer, Text: "noop", QueueOnly: true})
	if !errors.Is(err, host.ErrNoRun) || res.Queued || res.Run != nil {
		t.Fatalf("QueueOnly on idle = %+v, %v; want ErrNoRun with no Run", res, err)
	}
	if rec, err := runner.Record(ctx, s.ID); err != nil || len(rec.Runs) != 0 {
		t.Fatalf("idle Record after QueueOnly = %d runs, %v; want 0 runs", len(rec.Runs), err)
	}
	// Missing Session still reports not_found.
	if _, err := runner.Send(ctx, host.MessageRequest{SessionID: "missing", Text: "noop", QueueOnly: true}); !models.IsCode(err, models.CodeNotFound) {
		t.Fatalf("QueueOnly on missing = %v, want not_found", err)
	}
	// Running Session: QueueOnly enqueues normally.
	done := startRun(t, runner, s.ID, "hello")
	waitCall(t, model, 0)
	res, err = runner.Send(ctx, host.MessageRequest{SessionID: s.ID, Kind: host.MessageKindSteer, Text: "in-flight", QueueOnly: true})
	if err != nil || !res.Queued || res.MessageID == "" || res.Run != nil {
		t.Fatalf("QueueOnly on running = %+v, %v; want queued", res, err)
	}
	close(model.release[0])
	waitCall(t, model, 1)
	close(model.release[1])
	settled(t, done)
	if got := transcriptOf(t, runner, s.ID); !equal(got, []string{"user:hello", "assistant:first", "user:in-flight", "assistant:second"}) {
		t.Fatalf("transcript = %v", got)
	}
}
