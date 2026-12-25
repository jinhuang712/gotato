package host_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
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

// What a service keeps with a prompt or a message is in the Record and in every
// Event that holds the message, as it was sent. The model reads the words alone.
func TestAMessageKeepsItsMetadata(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := newStagedModel(false, "first", "second", "third")
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", model)
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})

	by := map[string]string{"by": "ann"}
	done := make(chan error, 1)
	go func() {
		_, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "hello", PromptMetadata: by})
		done <- err
	}()
	waitCall(t, model, 0)
	by["by"] = "changed since"
	if result, err := runner.Send(ctx, host.MessageRequest{SessionID: s.ID, Text: "metric", Metadata: map[string]string{"by": "bob"}}); err != nil || !result.Queued {
		t.Fatalf("Send = %+v, %v; want queued", result, err)
	}
	close(model.release[0])
	close(model.release[1])
	if err := testkit.Receive(t, "the Run", done); err != nil {
		t.Fatal(err)
	}
	close(model.release[2])
	if result, err := runner.Send(ctx, host.MessageRequest{SessionID: s.ID, Text: "thanks", Metadata: map[string]string{"by": "cid"}}); err != nil || result.Queued {
		t.Fatalf("Send = %+v, %v; want a Run of its own", result, err)
	}

	events, err := runner.Events(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, event := range events {
		switch e := event.(type) {
		case core.MessageQueued:
			kept = append(kept, "queued "+e.Message.Parts[0].Metadata["by"])
		case core.MessageCommitted:
			kept = append(kept, models.TextOf(e.Message)+" "+e.Message.Parts[0].Metadata["by"])
		}
	}
	if want := []string{"hello ann", "queued bob", "metric bob", "thanks cid"}; !equal(kept, want) {
		t.Errorf("the Events keep %q, want %q", kept, want)
	}
	for _, message := range model.request(2) {
		for _, part := range message.Parts {
			if part.Metadata != nil {
				t.Errorf("the model was sent %v with %q", part.Metadata, part.Text)
			}
		}
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Continue: true, PromptMetadata: by}); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Errorf("Run = %v, want invalid_argument for the metadata of no prompt", err)
	}
}

func TestSteerReachesTheRunAtItsNextTurn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := newStagedModel(false, "first", "second")
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", model)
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
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", model)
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
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", model)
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
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", model)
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
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", model)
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
	runner := messageRunner(t, testkit.MemStore(), "instance-a", "", model)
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
	store := testkit.MemStore()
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
	testkit.Eventually(t, "the second model call", func() bool { return model.Calls() >= 2 })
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
	response := testkit.Receive(t, "the named abort to stop the Run", result)
	if response.Result.Status != core.RunStatusCanceled {
		t.Fatalf("the aborted Run settled as %q, want canceled", response.Result.Status)
	}
	close(block)
}

// A request ID is recorded in run_started and in the Run's record, and
// echoed in the response, for a Run and for a message that starts one.
func TestRequestIDIsRecordedAndEchoed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := instanceRunner(t, testkit.MemStore(), "instance-a", testkit.EchoModel{}, steadyLiveness)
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
