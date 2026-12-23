package core

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// extensionFault is a ContextTransformer that fails or panics on every call.
// It is blocking unless advisory is set.
type extensionFault struct {
	advisory bool
	panics   bool
}

func (f extensionFault) Transform(_ context.Context, _ ContextSnapshot) ([]models.Message, error) {
	if f.panics {
		panic("extension exploded")
	}
	return nil, errors.New("extension refused")
}

func (f extensionFault) Advisory() bool { return f.advisory }

// A blocking extension that fails settles the Run before the Model is called,
// and the Record holds exactly one RunEnded.
func TestBlockingExtensionFailureSettlesTheRun(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
	agent, err := NewSession(context.Background(), WithModel(model), WithExtension(extensionFault{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	seen := recordAll(t, agent)
	result, err := agent.Prompt(context.Background(), models.UserMessage("hello"))
	if !models.IsCode(err, models.CodeExtensionFailure) {
		t.Fatalf("blocking extension failure = %v", err)
	}
	if result.Status != RunStatusFailed {
		t.Fatalf("result = %+v", result)
	}
	if model.calls() != 0 {
		t.Fatalf("Model was called %d times after a blocking failure", model.calls())
	}
	terminal := 0
	for _, event := range seen.events() {
		if ended, ok := event.(RunEnded); ok {
			terminal++
			if ended.Status != RunStatusFailed || ended.Cause != models.CodeExtensionFailure {
				t.Fatalf("RunEnded = %+v", ended)
			}
		}
		if _, ok := event.(ExtensionFailed); ok {
			t.Fatal("a blocking failure settles the Run; it is not an advisory ExtensionFailed")
		}
	}
	if terminal != 1 {
		t.Fatalf("terminal events = %d", terminal)
	}
}

// An advisory extension that fails is recorded as a stored ExtensionFailed
// Event, and the Run goes on.
func TestAdvisoryExtensionFailureIsRecordedAndTheRunGoesOn(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
	agent, err := NewSession(context.Background(), WithModel(model), WithExtension(extensionFault{advisory: true}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	seen := recordAll(t, agent)
	result, err := agent.Prompt(context.Background(), models.UserMessage("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != RunStatusCompleted {
		t.Fatalf("result = %+v", result)
	}
	var failed []ExtensionFailed
	for _, event := range seen.events() {
		if e, ok := event.(ExtensionFailed); ok {
			failed = append(failed, e)
		}
	}
	if len(failed) != 1 {
		t.Fatalf("ExtensionFailed Events = %+v", failed)
	}
	if failed[0].Stage != "ContextTransformer" || failed[0].Code != models.CodeExtensionFailure || failed[0].Number == 0 {
		t.Fatalf("ExtensionFailed = %+v", failed[0])
	}
	if failed[0].Class() != EventClassStored {
		t.Fatalf("ExtensionFailed class = %s", failed[0].Class())
	}
}

func TestExtensionPanicIsRecovered(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
	agent, err := NewSession(context.Background(), WithModel(model), WithExtension(extensionFault{panics: true}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	if _, err := agent.Prompt(context.Background(), models.UserMessage("hello")); !models.IsCode(err, models.CodeExtensionFailure) {
		t.Fatalf("panicking extension = %v", err)
	}
	if got := agent.Status(); got != SessionStatusIdle {
		t.Fatalf("status after a panicking extension = %s", got)
	}
}

// publicError is an error whose raw text holds a secret and whose public text
// does not.
type publicError struct{}

func (publicError) Error() string { return "dial tcp 10.0.3.7:5432: password=hunter2" }

func (publicError) Public() string { return "the order service is unavailable" }

// failingTool returns err from Execute.
type failingTool struct{ err error }

func (t failingTool) Spec() models.ToolSpec { return (&scriptedTool{}).Spec() }

func (t failingTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return models.ToolResult{}, t.err
}

func failedToolText(t *testing.T, err error) string {
	t.Helper()
	session, serr := NewSession(context.Background(), WithModel(echoToolModel("call-1")), WithTools(failingTool{err: err}))
	if serr != nil {
		t.Fatal(serr)
	}
	defer func() { _ = session.Close(context.Background()) }()
	if _, perr := session.Prompt(context.Background(), models.UserMessage("go")); perr != nil {
		t.Fatal(perr)
	}
	for _, m := range session.Transcript().Messages() {
		if m.ToolResult != nil {
			return m.ToolResult.SafeError
		}
	}
	t.Fatal("no tool result")
	return ""
}

// SafeError does not carry the text of an error the Tool returned, unless the
// error says it is public.
func TestSafeErrorKeepsOnlyPublicText(t *testing.T) {
	t.Parallel()
	raw := failedToolText(t, errors.New("dial tcp 10.0.3.7:5432: password=hunter2"))
	if strings.Contains(raw, "hunter2") || !strings.Contains(raw, "tool failed") {
		t.Fatalf("SafeError = %q", raw)
	}
	wrapped := failedToolText(t, runtimeError(models.CodeStoreFailure, "db", "the store is down", errors.New("password=hunter2")))
	if strings.Contains(wrapped, "hunter2") {
		t.Fatalf("SafeError = %q", wrapped)
	}
	if got := failedToolText(t, publicError{}); got != "the order service is unavailable" {
		t.Fatalf("SafeError = %q, want the public text", got)
	}
}

// The Message of an extension failure is fixed; the extension's text stays on
// the Cause.
func TestGuardDoesNotCarryRawErrorText(t *testing.T) {
	t.Parallel()
	_, failure := guard(context.Background(), "stage", func() (int, error) { return 0, errors.New("password=hunter2") })
	if failure == nil || strings.Contains(failure.Error(), "hunter2") || failure.Cause == nil {
		t.Fatalf("failure = %v", failure)
	}
}

// panicAdvisory fails every call, and panics when asked whether that is advisory.
type panicAdvisory struct{ extensionFault }

func (panicAdvisory) Advisory() bool { panic("advisory exploded") }

// An Extension whose Advisory panics is blocking: its failure fails the Run.
func TestAdvisoryPanicCountsAsBlocking(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
	agent, err := NewSession(context.Background(), WithModel(model), WithExtension(panicAdvisory{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	if _, err := agent.Prompt(context.Background(), models.UserMessage("hello")); !models.IsCode(err, models.CodeExtensionFailure) {
		t.Fatalf("Prompt = %v", err)
	}
}
