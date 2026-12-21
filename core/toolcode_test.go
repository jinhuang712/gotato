package core

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// claimingCodeTool returns a result that claims a Code Core owns.
type claimingCodeTool struct{}

func (claimingCodeTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "claim", Effect: models.ToolEffectRead}
}

func (claimingCodeTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return models.ToolResult{Code: models.CodeToolNotLoaded, Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "ok"}}}, nil
}

// codeFailingTool returns an error a Tool made.
type codeFailingTool struct{ err error }

func (codeFailingTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "fail", Effect: models.ToolEffectRead}
}

func (f codeFailingTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return models.ToolResult{}, f.err
}

// useRecordingTool keeps the ToolUse it was called with.
type useRecordingTool struct{ got *models.ToolUse }

func (useRecordingTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "use", Effect: models.ToolEffectRead}
}

func (u useRecordingTool) Execute(_ context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	*u.got = use
	return models.ToolResult{Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "ok"}}}, nil
}

// A failed Tool Result says why through Code, and ToolEnded carries the same
// Code, so a subscriber does not read SafeError.
func TestAFailedToolResultCarriesItsCode(t *testing.T) {
	t.Parallel()
	set, _ := ordersSet()
	cases := []struct {
		name   string
		script []models.ModelEvent
		want   models.ErrorCode
	}{
		{"a call to a tool that was not loaded", callTool("c1", "orders.refund"), models.CodeToolNotLoaded},
		{"a call to an unknown tool", callTool("c1", "nothing"), models.CodeToolResolutionFailure},
		{"a Tool that returns an error", callTool("c1", "fail"), models.CodeToolExecutionFailure},
		{"a Tool that returns a RuntimeError", callTool("c1", "failrt"), models.CodeDeadlineExceeded},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model := &recordingModel{scripts: [][]models.ModelEvent{tc.script, finalScript("done")}}
			agent := newSearchSession(t, model, WithToolSet(set), WithTools(
				codeFailingTool{err: errors.New("boom")},
				renamedFailing{codeFailingTool{err: runtimeError(models.CodeDeadlineExceeded, "Tool", "too slow", nil)}},
			))
			events, err := agent.Subscribe(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = events.Close() }()
			if _, err := agent.Prompt(context.Background(), models.UserMessage("go")); err != nil {
				t.Fatal(err)
			}
			result := onlyCommittedResult(t, agent)
			if result.Code != tc.want {
				t.Fatalf("result code = %q, want %q (text %q)", result.Code, tc.want, result.SafeError)
			}
			for {
				event, err := events.Next(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				if ended, ok := event.(ToolEnded); ok {
					if ended.Code != tc.want {
						t.Fatalf("tool_ended code = %q, want %q", ended.Code, tc.want)
					}
					return
				}
			}
		})
	}
}

type renamedFailing struct{ codeFailingTool }

func (renamedFailing) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "failrt", Effect: models.ToolEffectRead}
}

// A call that succeeded has no Code, and a Tool cannot give its result one.
func TestAToolCannotSetTheCodeOfItsResult(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{callTool("c1", "claim"), finalScript("done")}}
	agent := newSearchSession(t, model, WithTools(claimingCodeTool{}))
	if _, err := agent.Prompt(context.Background(), models.UserMessage("go")); err != nil {
		t.Fatal(err)
	}
	results := committedResults(agent)
	if len(results) != 1 || results[0].Code != "" || !results[0].Executed {
		t.Fatalf("committed = %+v, want an executed result with no code", results)
	}
}

// A malformed argument fails with tool_argument_failure.
func TestAnInvalidArgumentCarriesItsCode(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{
		{{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: "c1", ToolID: "claim", Arguments: []byte("{")}}, {Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls}},
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithTools(claimingCodeTool{}))
	if _, err := agent.Prompt(context.Background(), models.UserMessage("go")); err != nil {
		t.Fatal(err)
	}
	if result := onlyCommittedResult(t, agent); result.Code != models.CodeToolArgumentFailure {
		t.Fatalf("code = %q, want %q", result.Code, models.CodeToolArgumentFailure)
	}
}

// A Result stored before Code existed reads back with no Code, and a Result with
// none writes no `code` field.
func TestAToolResultWithoutACodeKeepsItsJSON(t *testing.T) {
	t.Parallel()
	var old models.ToolResult
	if err := json.Unmarshal([]byte(`{"call_id":"c1","status":"failed","safe_error":"tool_resolution_failure: unknown tool \"x\"","executed":false}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.Code != "" {
		t.Fatalf("code = %q, want none", old.Code)
	}
	raw, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"code"`) {
		t.Fatalf("json = %s, want no code field", raw)
	}
}

// onlyCommittedResult is the one Tool Result in the Session's Transcript.
func onlyCommittedResult(t *testing.T, agent *Session) models.ToolResult {
	t.Helper()
	results := committedResults(agent)
	if len(results) != 1 {
		t.Fatalf("committed %d Tool Results, want 1", len(results))
	}
	return results[0]
}

// A Tool and a PreToolUse read which Session a call belongs to.
func TestToolUseNamesItsSession(t *testing.T) {
	t.Parallel()
	var got models.ToolUse
	model := &recordingModel{scripts: [][]models.ModelEvent{callTool("c1", "use"), finalScript("done")}}
	agent := newSearchSession(t, model, WithTools(useRecordingTool{got: &got}))
	if _, err := agent.Prompt(context.Background(), models.UserMessage("go")); err != nil {
		t.Fatal(err)
	}
	if got.SessionID == "" || got.SessionID != agent.ID() {
		t.Fatalf("ToolUse.SessionID = %q, want %q", got.SessionID, agent.ID())
	}
}

// beforeRecorder keeps the ToolUse a PreToolUse was called with.
type beforeRecorder struct{ got *models.ToolUse }

func (b beforeRecorder) Before(_ context.Context, use models.ToolUse) (PreToolDecision, error) {
	*b.got = use
	return PreToolDecision{}, nil
}

// A PreToolUse reads the Session of the call, so a person can be asked in the
// right conversation.
func TestPreToolUseSeesTheSessionOfTheCall(t *testing.T) {
	t.Parallel()
	var got models.ToolUse
	var ran models.ToolUse
	model := &recordingModel{scripts: [][]models.ModelEvent{callTool("c1", "use"), finalScript("done")}}
	agent := newSearchSession(t, model, WithTools(useRecordingTool{got: &ran}), WithExtension(beforeRecorder{got: &got}))
	if _, err := agent.Prompt(context.Background(), models.UserMessage("go")); err != nil {
		t.Fatal(err)
	}
	if got.CallID != "c1" {
		t.Fatalf("Before saw call %q, want c1", got.CallID)
	}
	if got.SessionID == "" || got.SessionID != agent.ID() {
		t.Fatalf("Before: ToolUse.SessionID = %q, want %q", got.SessionID, agent.ID())
	}
}
