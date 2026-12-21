package host_test

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

type hangingStream struct{ sent bool }

func (s *hangingStream) Recv(ctx context.Context) (models.ModelEvent, error) {
	if !s.sent {
		s.sent = true
		return models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: "partial"}, nil
	}
	<-ctx.Done()
	return models.ModelEvent{}, ctx.Err()
}

func (s *hangingStream) Close() error { return nil }

// kindsOf lists the message Events of a Session in order, as "kind:source".
func messageKinds(t *testing.T, runner *host.Runner, id string) []string {
	t.Helper()
	events, err := runner.Events(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, event := range events {
		switch e := event.(type) {
		case core.MessageQueued:
			out = append(out, "queued:"+string(e.Source))
		case core.MessageCommitted:
			if e.Source != core.MessageSourcePrompt {
				out = append(out, "committed:"+string(e.Source))
			}
		case core.MessageDropped:
			out = append(out, "dropped:"+string(e.Source))
		case core.AbortRequested:
			out = append(out, "abort")
		}
	}
	return out
}

func TestSteerReachesTheRunAtItsNextTurn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := newStagedModel(false, "first", "second")
	runner := messageRunner(t, memStore(), "instance-a", "", model)
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})

	done := startRun(t, runner, s.ID, "hello")
	waitCall(t, model, 0)
	result, err := runner.Send(ctx, host.MessageRequest{SessionID: s.ID, Kind: host.MessageKindSteer, Text: "prefer metric"})
	if err != nil || !result.Queued || result.MessageID == "" || result.Run != nil {
		t.Fatalf("Send = %+v, %v; want queued with an ID", result, err)
	}
	close(model.release[0])
	waitCall(t, model, 1)
	// The steer reached the second call, and was not in the first.
	if got := texts(model.request(1)); !equal(got, []string{"user:hello", "assistant:first", "user:prefer metric"}) {
		t.Fatalf("second request = %v", got)
	}
	close(model.release[1])
	settled(t, done)

	if got := transcriptOf(t, runner, s.ID); !equal(got, []string{"user:hello", "assistant:first", "user:prefer metric", "assistant:second"}) {
		t.Fatalf("transcript = %v", got)
	}
	if got := messageKinds(t, runner, s.ID); !equal(got, []string{"queued:steer", "committed:steer"}) {
		t.Fatalf("message events = %v", got)
	}
}

// A queued message taken back reaches no model call, and its text comes back.
func TestAQueuedMessageIsWithdrawn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := newStagedModel(false, "first")
	runner := messageRunner(t, memStore(), "instance-a", "", model)
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if _, err := runner.Withdraw(ctx, s.ID, "none"); !errors.Is(err, host.ErrNoRun) {
		t.Errorf("Withdraw with no Run = %v, want ErrNoRun", err)
	}
	done := startRun(t, runner, s.ID, "hello")
	waitCall(t, model, 0)
	sent, err := runner.Send(ctx, host.MessageRequest{SessionID: s.ID, Kind: host.MessageKindFollowUp, Text: "and then"})
	if err != nil {
		t.Fatal(err)
	}
	if message, err := runner.Withdraw(ctx, s.ID, sent.MessageID); err != nil || models.TextOf(message) != "and then" {
		t.Errorf("Withdraw = %+v, %v", message, err)
	}
	if _, err := runner.Withdraw(ctx, s.ID, sent.MessageID); !models.IsCode(err, models.CodeInvalidState) {
		t.Errorf("a second Withdraw = %v, want invalid_state", err)
	}
	close(model.release[0])
	settled(t, done)
	if got := transcriptOf(t, runner, s.ID); !equal(got, []string{"user:hello", "assistant:first"}) {
		t.Errorf("transcript = %v", got)
	}
	if got := messageKinds(t, runner, s.ID); !equal(got, []string{"queued:follow_up", "dropped:follow_up"}) {
		t.Errorf("message events = %v", got)
	}
}

func TestFollowUpKeepsTheRunGoingWhereItWouldSettle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := newStagedModel(false, "first", "second")
	runner := messageRunner(t, memStore(), "instance-a", "", model)
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})

	done := startRun(t, runner, s.ID, "hello")
	waitCall(t, model, 0)
	if _, err := runner.Send(ctx, host.MessageRequest{SessionID: s.ID, Kind: host.MessageKindFollowUp, Text: "and then summarize"}); err != nil {
		t.Fatal(err)
	}
	close(model.release[0])
	waitCall(t, model, 1)
	close(model.release[1])
	result := settled(t, done)
	if result.Result.Status != core.RunStatusCompleted || result.FinalText != "second" {
		t.Fatalf("result = %+v", result)
	}
	if got := transcriptOf(t, runner, s.ID); !equal(got, []string{"user:hello", "assistant:first", "user:and then summarize", "assistant:second"}) {
		t.Fatalf("transcript = %v", got)
	}
	if got := messageKinds(t, runner, s.ID); !equal(got, []string{"queued:follow_up", "committed:follow_up"}) {
		t.Fatalf("message events = %v", got)
	}
}

func TestInterruptCutsTheModelCallAndStartsTheNextTurn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := newStagedModel(true, "", "B done")
	runner := messageRunner(t, memStore(), "instance-a", "", model)
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})

	done := startRun(t, runner, s.ID, "do A")
	waitCall(t, model, 0)
	if _, err := runner.Send(ctx, host.MessageRequest{SessionID: s.ID, Kind: host.MessageKindInterrupt, Text: "do B instead"}); err != nil {
		t.Fatal(err)
	}
	waitCall(t, model, 1)
	close(model.release[1])
	result := settled(t, done)
	if result.Result.Status != core.RunStatusCompleted || result.FinalText != "B done" {
		t.Fatalf("result = %+v", result)
	}
	// The Transcript keeps the cut-off reply and the notice of its cut, and
	// the model reads both: what it had said, and why it stops there.
	const told = "The reply above was cut off here due to user interrupt."
	if got := transcriptOf(t, runner, s.ID); !equal(got, []string{"user:do A", "assistant:partial", "notice:" + told, "user:do B instead", "assistant:B done"}) {
		t.Fatalf("transcript = %v", got)
	}
	if got := texts(model.request(1)); !equal(got, []string{"user:do A", "assistant:partial", `notice:<system:reply_cut_off>` + told + "</system:reply_cut_off>", "user:do B instead"}) {
		t.Fatalf("second request = %v", got)
	}
	if got := messageKinds(t, runner, s.ID); !equal(got, []string{"queued:interrupt", "committed:interrupt"}) {
		t.Fatalf("message events = %v", got)
	}
}

func TestStopCancelsTheRunAndKeepsWhatItCommitted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := newStagedModel(true)
	runner := messageRunner(t, memStore(), "instance-a", "", model)
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})

	done := make(chan host.RunResponse, 1)
	go func() {
		result, _ := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "do A"})
		done <- result
	}()
	waitCall(t, model, 0)
	if err := runner.AbortSession(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	result := settled(t, done)
	if result.Result.Status != core.RunStatusCanceled {
		t.Fatalf("status = %q, want canceled", result.Result.Status)
	}
	if got := transcriptOf(t, runner, s.ID); !equal(got, []string{"user:do A", "assistant:partial", "notice:The reply above was cut off here due to user interrupt."}) {
		t.Fatalf("transcript = %v", got)
	}
	if got := messageKinds(t, runner, s.ID); !equal(got, []string{"abort"}) {
		t.Fatalf("message events = %v", got)
	}
	// With nothing running, a Stop finds nothing to stop.
	if err := runner.AbortSession(ctx, s.ID); !errors.Is(err, host.ErrNoRun) {
		t.Fatalf("Stop with no Run = %v", err)
	}
}

func TestAMessageAfterTheRunStartsANewRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := newStagedModel(false, "first", "second")
	close(model.release[0])
	close(model.release[1])
	runner := messageRunner(t, memStore(), "instance-a", "", model)
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "hello"}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []host.MessageKind{host.MessageKindFollowUp} {
		result, err := runner.Send(ctx, host.MessageRequest{SessionID: s.ID, Kind: kind, Text: "one more thing"})
		if err != nil || result.Queued || result.Run == nil || result.Run.FinalText != "second" {
			t.Fatalf("Send = %+v, %v; want a new Run", result, err)
		}
	}
	if got := transcriptOf(t, runner, s.ID); !equal(got, []string{"user:hello", "assistant:first", "user:one more thing", "assistant:second"}) {
		t.Fatalf("transcript = %v", got)
	}
}

func TestSendRefusesWhatItCannotUse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	runner := messageRunner(t, memStore(), "instance-a", "", testkit.EchoModel{})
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
	store := memStore()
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
	store := memStore()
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
	if !seen.Wait(5*time.Second, func(event core.Event) bool {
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

func TestMessageEventsReachTheInstanceStream(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := newStagedModel(false, "first", "second")
	runner := messageRunner(t, memStore(), "instance-a", "", model)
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
		seen.Wait(5*time.Second, func(event core.Event) bool { return event.Kind() == kind })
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
	runner := messageRunner(t, memStore(), "instance-a", "", testkit.EchoModel{})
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
		for deadline := time.Now().Add(5 * time.Second); runner.ActiveRuns() > 0; runtime.Gosched() {
			if time.Now().After(deadline) {
				t.Fatal("the Runs did not end")
			}
		}
		events, err := runner.Events(ctx, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		ended := map[models.MessageID]bool{}
		var queued []models.MessageID
		for _, event := range events {
			switch e := event.(type) {
			case core.MessageQueued:
				queued = append(queued, e.MessageID)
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

// A message that started a Run which was refused before it ran (the Instance
// is draining) carries no Run in its result.
func TestSendRefusedBeforeItRanHasNoRun(t *testing.T) {
	t.Parallel()
	runner, err := host.New(host.Config{
		Store:    memStore(),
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

// runIDOf returns the ID of the Session's last started Run, read from its
// stored Events.
func runIDOf(t *testing.T, runner *host.Runner, sessionID string) models.RunID {
	t.Helper()
	events, err := runner.Events(context.Background(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	var id models.RunID
	for _, event := range events {
		if started, ok := event.(core.RunStarted); ok {
			id = started.RunID
		}
	}
	if id == "" {
		t.Fatal("no run_started in the Session's Events")
	}
	return id
}

// An abort that names a Run stops that Run only. A repeat of an abort whose
// answer was lost, with the ID of the Run it meant, finds that Run over and
// leaves the Run that follows alone.
func TestAbortSessionNamesARun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := memStore()
	model := testkit.NewFakeModel(testkit.Text("first"), testkit.Text("second"))
	a := instanceRunner(t, store, "instance-a", model, steadyLiveness)
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := a.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}

	// The first Run is over; the next one is going.
	block := make(chan struct{})
	model.Block = block
	result := make(chan host.RunResponse, 1)
	go func() {
		response, _ := a.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "two"})
		result <- response
	}()
	deadline := time.Now().Add(10 * time.Second)
	for model.Calls() < 2 {
		if time.Now().After(deadline) {
			t.Fatal("the second Run did not reach the model")
		}
		time.Sleep(5 * time.Millisecond)
	}
	second := runIDOf(t, a, s.ID)
	if second == first.Result.RunID {
		t.Fatalf("both Runs have the ID %q", second)
	}

	// The late abort of the first Run: it names a Run that is over.
	if err := a.AbortSession(ctx, s.ID, host.AbortRun(first.Result.RunID)); !errors.Is(err, host.ErrNoRun) {
		t.Fatalf("AbortSession of a Run that is over = %v, want ErrNoRun", err)
	}
	select {
	case response := <-result:
		t.Fatalf("the abort of another Run stopped the second Run: %+v", response.Result)
	case <-time.After(100 * time.Millisecond):
	}
	// Naming the Run that is going stops it.
	if err := a.AbortSession(ctx, s.ID, host.AbortRun(second)); err != nil {
		t.Fatalf("AbortSession of the Run going = %v", err)
	}
	select {
	case response := <-result:
		if response.Result.Status != core.RunStatusCanceled {
			t.Fatalf("the aborted Run settled as %q, want canceled", response.Result.Status)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the named abort did not stop the Run")
	}
	close(block)
}

// A request ID is recorded in run_started and in the Run's record, and
// echoed in the response, for a Run and for a message that starts one.
func TestRequestIDIsRecordedAndEchoed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := instanceRunner(t, memStore(), "instance-a", testkit.EchoModel{}, steadyLiveness)
	response, err := a.Run(ctx, host.RunRequest{Prompt: "hi", RequestID: "req-1"})
	if err != nil {
		t.Fatal(err)
	}
	if response.RequestID != "req-1" {
		t.Fatalf("RunResponse.RequestID = %q, want req-1", response.RequestID)
	}
	sent, err := a.Send(ctx, host.MessageRequest{SessionID: response.SessionID, Text: "again", RequestID: "req-2"})
	if err != nil {
		t.Fatal(err)
	}
	if sent.RequestID != "req-2" || sent.Run == nil || sent.Run.RequestID != "req-2" {
		t.Fatalf("Send result = %+v, want req-2 on the result and on the Run it started", sent)
	}
	events, err := a.Events(ctx, response.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	var recorded []string
	for _, event := range events {
		if started, ok := event.(core.RunStarted); ok {
			recorded = append(recorded, started.RequestID)
		}
	}
	if len(recorded) != 2 || recorded[0] != "req-1" || recorded[1] != "req-2" {
		t.Fatalf("run_started request IDs = %v, want [req-1 req-2]", recorded)
	}
	record, err := a.Record(ctx, response.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	runs := record.Runs
	if len(runs) != 2 || runs[0].RequestID != "req-1" || runs[1].RequestID != "req-2" {
		t.Fatalf("Runs = %+v, want request IDs req-1 and req-2", runs)
	}
}

// A Session ID that is taken has a code of its own.
func TestSessionExistsHasItsOwnCode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := instanceRunner(t, memStore(), "instance-a", testkit.EchoModel{}, steadyLiveness)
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

// A message answered "queued" is in the Record as message_queued. When the
// writer that took it dies before it commits, the Instance that takes the
// Session over must say what became of it: message_dropped with the reason
// writer_gone, so the Record never keeps an accepted message that nothing
// resolves.
func TestQueuedMessageOfADeadWriterIsDroppedOnTakeover(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := memStore()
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
	deadline := time.Now().Add(10 * time.Second)
	for model.Calls() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the Run did not reach the model")
		}
		time.Sleep(5 * time.Millisecond)
	}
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
			queued = queued || string(e.MessageID) == sent.MessageID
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
}

func TestSendQueueOnlyRefusesIdleWithoutStartingARun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := newStagedModel(false, "first", "second")
	runner := messageRunner(t, memStore(), "instance-a", "", model)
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
