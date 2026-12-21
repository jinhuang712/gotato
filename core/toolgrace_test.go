package core

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// endingTool waits until its ctx ends and then returns text, with the ctx's
// error unless quiet is set. An empty text is a result with no content.
type endingTool struct {
	started chan struct{}
	text    string
	quiet   bool
}

func (t endingTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "slow", InputSchema: []byte(`{"type":"object"}`)}
}

func (t endingTool) Execute(ctx context.Context, _ models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	t.started <- struct{}{}
	<-ctx.Done()
	var result models.ToolResult
	if t.text != "" {
		result.Content = []models.ContentPart{{Kind: models.ContentKindText, Text: t.text}}
		result.Metadata = map[string]string{"from": "tool"}
	}
	if t.quiet {
		return result, nil
	}
	return result, ctx.Err()
}

// ignoringTool ignores its ctx until release is closed.
type ignoringTool struct{ started, release chan struct{} }

func (t ignoringTool) Spec() models.ToolSpec { return endingTool{}.Spec() }

func (t ignoringTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	t.started <- struct{}{}
	<-t.release
	return models.ToolResult{}, nil
}

// cancelOnceStarted prompts agent, cancels the Run once calls tools started,
// and returns how long the Run took to settle after that.
func cancelOnceStarted(t *testing.T, agent *Session, started <-chan struct{}, calls int) time.Duration {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := agent.Prompt(ctx, models.UserMessage("go"))
		done <- err
	}()
	timeout := time.After(10 * time.Second)
	for range calls {
		select {
		case <-started:
		case <-timeout:
			t.Fatal("the Tools did not start")
		}
	}
	canceled := time.Now()
	cancel()
	select {
	case err := <-done:
		if !models.IsCode(err, models.CodeCanceled) {
			t.Fatalf("the canceled Run's error = %v", err)
		}
	case <-timeout:
		t.Fatal("the canceled Run did not settle")
	}
	return time.Since(canceled)
}

// What a Tool returns once its ctx ended is kept after the notice of how the
// call ended, and the next request holds both; the Status, the Code and the
// SafeError are Core's, and a Tool that returns no content leaves no content.
func TestACallThatEndedKeepsWhatItsToolReturned(t *testing.T) {
	t.Parallel()
	const deadlineText = "deadline_exceeded: the tool did not finish within ToolCallDeadline (300ms); its outcome is unknown"
	ends := []struct {
		name     string
		deadline time.Duration
		status   models.ToolResultStatus
		code     models.ErrorCode
		notice   string
	}{
		{"the Run is canceled", -1, models.ToolResultStatusCanceled, "", canceledCallText},
		{"the call passes its deadline", 300 * time.Millisecond, models.ToolResultStatusFailed, models.CodeDeadlineExceeded, deadlineText},
	}
	returns := []struct {
		name, text string
		quiet      bool
	}{{"output and the error", "half", false}, {"output and no error", "half", true}, {"the error alone", "", false}}
	for _, end := range ends {
		for _, returned := range returns {
			t.Run(end.name+", "+returned.name, func(t *testing.T) {
				tool := endingTool{started: make(chan struct{}, 1), text: returned.text, quiet: returned.quiet}
				model := &recordingModel{scripts: [][]models.ModelEvent{callTool("c1", "slow"), finalScript("done")}}
				agent, err := NewSession(context.Background(), WithModel(model), WithTools(tool), WithLimits(Limits{ToolCallDeadline: end.deadline}))
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = agent.Close(context.Background()) }()
				if end.deadline < 0 {
					cancelOnceStarted(t, agent, tool.started, 1)
				}
				if _, err := agent.Prompt(context.Background(), models.UserMessage("go on")); err != nil {
					t.Fatal(err)
				}
				want := ""
				if returned.text != "" {
					want = end.notice + "\n" + returned.text
				}
				if sent := textOfResult(resultOf(t, model, 1, "c1")); sent != want {
					t.Errorf("the Model read %q, want %q", sent, want)
				}
				got := committedResults(agent)[0]
				if got.Status != end.status || got.Code != end.code || got.SafeError != end.notice || !got.Executed {
					t.Errorf("committed = %+v, want %s, code %q, %q, executed", got, end.status, end.code, end.notice)
				}
				if kept := got.Metadata["from"] == "tool"; kept != (returned.text != "") {
					t.Errorf("metadata = %v", got.Metadata)
				}
			})
		}
	}
}

// A large output kept of a canceled call is spilled, and the part that stays
// in the Context starts with the notice.
func TestTheOutputOfACanceledCallIsSpilled(t *testing.T) {
	t.Parallel()
	tool := endingTool{started: make(chan struct{}, 1), text: strings.Repeat("x", testPage*2)}
	model := &recordingModel{scripts: [][]models.ModelEvent{callTool("c1", "slow")}}
	agent, err := NewSession(context.Background(), WithModel(model), WithTools(tool), WithTranscript(&spillCtxJournal{}), WithReadBack(testReadBack{testPage}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	cancelOnceStarted(t, agent, tool.started, 1)
	for _, m := range agent.Transcript().Messages() {
		if got := m.ToolResult; got != nil && got.CallID == "c1" {
			if got.Spilled == nil || !strings.HasPrefix(models.TextOf(m), canceledCallText+"\n") {
				t.Fatalf("committed = %.200q, spilled %v; want a spilled result that starts with the notice", models.TextOf(m), got.Spilled)
			}
			return
		}
	}
	t.Fatal("no committed Tool Result for c1")
}

// Parallel Tools that ignore their ctx hold a canceled Run for one grace, not
// for one each, and their calls end in source order.
func TestToolsThatIgnoreACancelCostOneGrace(t *testing.T) {
	t.Parallel()
	const calls = 6
	tool := ignoringTool{started: make(chan struct{}, calls), release: make(chan struct{})}
	defer close(tool.release)
	ids := make([]string, calls)
	for i := range ids {
		ids[i] = "slow"
	}
	agent, err := NewSession(context.Background(), WithModel(&recordingModel{scripts: [][]models.ModelEvent{callsScript(ids...)}}), WithTools(tool),
		WithLimits(Limits{MaxParallelTools: calls}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	log := recordAll(t, agent)
	// One grace for each call would be 3 s.
	if took := cancelOnceStarted(t, agent, tool.started, calls); took > 2*time.Second {
		t.Errorf("the canceled Run settled after %v, want one grace of 500ms", took)
	}
	var ended []models.ToolCallID
	for _, event := range log.events() {
		if e, ok := event.(ToolEnded); ok {
			ended = append(ended, e.CallID)
		}
	}
	if len(ended) != calls || !slices.IsSorted(ended) {
		t.Errorf("the calls ended as %v, want all %d in source order", ended, calls)
	}
	for _, m := range agent.Transcript().Messages() {
		result := m.ToolResult
		if result == nil {
			continue
		}
		if result.Status != models.ToolResultStatusCanceled || result.SafeError != canceledCallText || !result.Executed || len(m.Parts) != 0 {
			t.Errorf("committed = %+v, want canceled, executed, no content", result)
		}
	}
}

// A call that the end of its Run cut says why in a sentence, and the call
// behind it, which never started, says that it was not run.
func TestACallThatTheRunsEndCutSaysWhy(t *testing.T) {
	t.Parallel()
	const notRun = "This tool call was not run: the Run ended before it started."
	cases := []struct {
		name string
		wait time.Duration
		end  func(agent *Session, cancel context.CancelFunc)
		want string
	}{
		{"a stop", time.Minute, func(agent *Session, _ context.CancelFunc) { agent.Abort() }, "This tool call was stopped on request before it finished. It may have taken effect in part."},
		{"the caller's context", time.Minute, func(_ *Session, cancel context.CancelFunc) { cancel() }, "This tool call was stopped before it finished. It may have taken effect in part."},
		{"a deadline", 300 * time.Millisecond, func(*Session, context.CancelFunc) {}, "This tool call was stopped by a time limit before it finished. It may have taken effect in part."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tool := endingTool{started: make(chan struct{}, 2)}
			agent, err := NewSession(context.Background(), WithModel(&recordingModel{scripts: [][]models.ModelEvent{callsScript("slow", "slow")}}), WithTools(tool))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = agent.Close(context.Background()) }()
			ctx, cancel := context.WithTimeout(context.Background(), c.wait)
			defer cancel()
			go func() {
				<-tool.started
				c.end(agent, cancel)
			}()
			if _, err := agent.Prompt(ctx, models.UserMessage("go")); err == nil {
				t.Fatal("the Run completed, want it cut")
			}
			results := committedResults(agent)
			if len(results) != 2 {
				t.Fatalf("committed %d results, want 2", len(results))
			}
			if got := results[0]; got.SafeError != c.want || !got.Executed {
				t.Errorf("the call that ran = %q, executed %v; want %q", got.SafeError, got.Executed, c.want)
			}
			if got := results[1]; got.SafeError != notRun || got.Executed {
				t.Errorf("the call behind it = %q, executed %v; want %q", got.SafeError, got.Executed, notRun)
			}
		})
	}
}
