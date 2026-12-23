package core

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

type stalledTool struct {
	blocked <-chan struct{}
}

func (t stalledTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "slow", Name: "slow", Description: "stalls", InputSchema: []byte(`{"type":"object"}`)}
}

func (t stalledTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	<-t.blocked
	return models.ToolResult{Status: models.ToolResultStatusOK}, nil
}

// A Tool that ignores its context must not pin the Session goroutine: Abort has
// to settle the Run even though the worker never returns.
func TestAbortSettlesRunWithStalledTool(t *testing.T) {
	t.Parallel()
	blocked := make(chan struct{})
	defer close(blocked)
	call := models.ToolCall{ID: "c1", ToolID: "slow", Arguments: []byte(`{}`)}
	model := &testModel{scripts: [][]models.ModelEvent{
		{{Kind: models.ModelEventKindToolCall, ToolCall: &call}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls}},
		{{Kind: models.ModelEventKindTextDelta, Text: "done"}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}},
	}}
	agent, err := NewSession(context.Background(), WithModel(model), WithTools(stalledTool{blocked: blocked}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	events, err := agent.Subscribe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = events.Close() }()

	resultCh := make(chan error, 1)
	go func() {
		_, promptErr := agent.Prompt(context.Background(), models.UserMessage("go"))
		resultCh <- promptErr
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for {
		event, nextErr := events.Next(ctx)
		if nextErr != nil {
			t.Fatalf("waiting for the Tool to start: %v", nextErr)
		}
		if event.Kind() == EventKindToolStarted {
			break
		}
	}

	agent.Abort()
	select {
	case promptErr := <-resultCh:
		if !models.IsCode(promptErr, models.CodeCanceled) {
			t.Fatalf("prompt error = %v", promptErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not settle after Abort with a stalled Tool")
	}
}

// A Run aborted during one Tool of a sequential batch must not start the
// Tools after it: a Tool that ignores its context would carry out its side
// effect after the user stopped the Run. Before the fix nearly every Run
// launched them anyway and recorded them as unexecuted.
func TestAbortDoesNotLaunchLaterTools(t *testing.T) {
	t.Parallel()
	for attempt := range 20 {
		var agent *Session
		launched := 0
		var mu sync.Mutex
		abort := hookTool{id: "abort", hook: func() { agent.Abort() }}
		count := hookTool{id: "later", hook: func() { mu.Lock(); launched++; mu.Unlock() }}
		model := &testModel{scripts: [][]models.ModelEvent{
			callsScript("abort", "later", "later"),
			{{Kind: models.ModelEventKindTextDelta, Text: "done"}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}},
		}}
		var err error
		agent, err = NewSession(context.Background(), WithModel(model), WithTools(abort, count))
		if err != nil {
			t.Fatal(err)
		}
		log := recordAll(t, agent)
		if _, err := agent.Prompt(context.Background(), models.UserMessage("go")); !models.IsCode(err, models.CodeCanceled) {
			t.Fatalf("aborted Run error = %v", err)
		}
		_ = agent.Close(context.Background())
		mu.Lock()
		got := launched
		mu.Unlock()
		if got != 0 {
			t.Fatalf("attempt %d: %d Tools ran after Abort", attempt, got)
		}
		results := resultsByCall(agent.Transcript().Messages())
		for _, id := range []models.ToolCallID{"c2", "c3"} {
			result, ok := results[id]
			if !ok || result.Status != models.ToolResultStatusCanceled || result.Executed {
				t.Fatalf("attempt %d: result of %s = %+v (found %v)", attempt, id, result, ok)
			}
			if starts, ends := countCall(log.events(), EventKindToolStarted, id), countCall(log.events(), EventKindToolEnded, id); starts != 1 || ends != 1 {
				t.Fatalf("attempt %d: %s has %d starts and %d ends", attempt, id, starts, ends)
			}
		}
	}
}

// A Tool whose executor started before the Run was aborted may have carried out
// its side effect, so its result must not claim it never ran. Before the fix a
// Tool still running at Abort was recorded with Executed false.
func TestToolStartedBeforeAbortIsRecordedExecuted(t *testing.T) {
	t.Parallel()
	blocked := make(chan struct{})
	defer close(blocked)
	model := &testModel{scripts: [][]models.ModelEvent{
		callsScript("slow"),
		{{Kind: models.ModelEventKindTextDelta, Text: "done"}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}},
	}}
	agent, err := NewSession(context.Background(), WithModel(model), WithTools(stalledTool{blocked: blocked}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	log := recordAll(t, agent)
	done := make(chan error, 1)
	go func() {
		_, promptErr := agent.Prompt(context.Background(), models.UserMessage("go"))
		done <- promptErr
	}()
	deadline := time.Now().Add(10 * time.Second)
	for countCall(log.events(), EventKindToolStarted, "c1") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the Tool did not start")
		}
		time.Sleep(time.Millisecond)
	}
	agent.Abort()
	if err := <-done; !models.IsCode(err, models.CodeCanceled) {
		t.Fatalf("aborted Run error = %v", err)
	}
	result, ok := resultsByCall(agent.Transcript().Messages())["c1"]
	if !ok || result.Status != models.ToolResultStatusCanceled || !result.Executed {
		t.Fatalf("result of the started Tool = %+v (found %v)", result, ok)
	}
}

// deadlineTool waits for its ctx when honor is set, and otherwise ignores it
// and sleeps for sleep.
type deadlineTool struct {
	honor bool
	sleep time.Duration
}

func (t deadlineTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "slow", InputSchema: []byte(`{"type":"object"}`)}
}

func (t deadlineTool) Execute(ctx context.Context, _ models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	if t.honor {
		<-ctx.Done()
		return models.ToolResult{}, ctx.Err()
	}
	time.Sleep(t.sleep)
	return models.ToolResult{Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "late ok"}}}, nil
}

// A call that passes its ToolCallDeadline ends at the deadline, whether or not
// the Tool honors its ctx: the Model reads that it timed out, and the Run goes
// on.
func TestAToolCallEndsAtItsDeadline(t *testing.T) {
	t.Parallel()
	for _, honor := range []bool{false, true} {
		model := &recordingModel{scripts: [][]models.ModelEvent{callTool("c1", "slow"), finalScript("done")}}
		agent, err := NewSession(context.Background(), WithModel(model), WithTools(deadlineTool{honor: honor, sleep: 400 * time.Millisecond}),
			WithLimits(Limits{ToolCallDeadline: 50 * time.Millisecond}))
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if _, err := agent.Prompt(context.Background(), models.UserMessage("go")); err != nil {
			t.Fatalf("honor=%v: %v", honor, err)
		}
		if elapsed := time.Since(start); elapsed >= 300*time.Millisecond {
			t.Fatalf("honor=%v: the Run took %v, past the 50ms deadline", honor, elapsed)
		}
		result := resultOf(t, model, 1, "c1")
		want := "deadline_exceeded: the tool did not finish within ToolCallDeadline (50ms); its outcome is unknown"
		if result.Status != models.ToolResultStatusFailed || result.SafeError != want {
			t.Fatalf("honor=%v: the Model read %+v, want failed, %q", honor, result, want)
		}
		if committed := committedResults(agent); len(committed) != 1 || !committed[0].Executed {
			t.Fatalf("honor=%v: committed = %+v, want one executed result", honor, committed)
		}
		_ = agent.Close(context.Background())
	}
}
