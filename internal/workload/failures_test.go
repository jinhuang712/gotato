package workload

import (
	"context"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

func TestToolFailureAttribution(t *testing.T) {
	failed, ok, blocked, canceled := string(models.ToolResultStatusFailed), string(models.ToolResultStatusOK), string(models.ToolResultStatusBlocked), string(models.ToolResultStatusCanceled)
	cases := []struct {
		call    toolCall
		result  string
		cause   Cause
		code    string
		example string
	}{
		{toolCall{toolID: "orders.lookup", status: failed}, "tool_argument_failure: orders.lookup: arguments.id is required", CauseModel, "tool_argument_failure", ""},
		{toolCall{toolID: "x", status: failed}, `tool_resolution_failure: unknown tool "x"; available tools: a`, CauseModel, "tool_resolution_failure", ""},
		{toolCall{toolID: "orders.lookup", status: failed, executed: true}, "order 7 not found", CauseTool, "", "order 7 not found"},
		{toolCall{toolID: "orders.lookup", status: failed, executed: true}, "tool_execution_failure (Tool): tool panic: boom", CauseTool, "tool_execution_failure", ""},
		{toolCall{toolID: "orders.lookup", status: failed, executed: true}, "internal_invariant (Core): broken", CauseGotato, "internal_invariant", ""},
		{toolCall{toolID: "orders.lookup", status: blocked}, "refused by policy", CauseExtension, "", ""},
		{toolCall{toolID: "orders.lookup", status: canceled}, "context canceled", CauseCanceled, "", ""},
		// Without a committed result, the Event alone decides the cause.
		{toolCall{toolID: "orders.lookup", status: failed}, "", CauseModel, "", "orders.lookup: failed"},
	}
	for _, c := range cases {
		var committed *models.ToolResult
		if c.result != "" {
			committed = &models.ToolResult{SafeError: c.result}
		}
		f, isFailure := toolFailure(c.call, committed)
		if !isFailure || f.cause != c.cause || f.code != c.code || (c.example != "" && f.message != c.example) {
			t.Errorf("%+v %q: cause %s code %q message %q", c.call, c.result, f.cause, f.code, f.message)
		}
	}
	if _, isFailure := toolFailure(toolCall{status: ok, executed: true}, nil); isFailure {
		t.Fatal("an ok result is not a failure")
	}
}

func TestRunFailureAttribution(t *testing.T) {
	cases := map[models.ErrorCode]Cause{
		models.CodeModelFailure:         CauseProvider,
		models.CodeModelProtocolFailure: CauseProvider,
		models.CodeToolExecutionFailure: CauseTool,
		models.CodeToolArgumentFailure:  CauseModel,
		models.CodeExtensionFailure:     CauseExtension,
		models.CodeLimitExceeded:        CauseLimit,
		models.CodeDeadlineExceeded:     CauseLimit,
		models.CodeCanceled:             CauseCanceled,
		models.CodeInternalInvariant:    CauseGotato,
		models.CodeInvalidState:         CauseGotato,
	}
	for code, want := range cases {
		result := host.RunResponse{Result: core.RunResult{Status: core.RunStatusFailed, Error: models.ErrorOf(code, "x")}}
		if f, failed := runFailure(result, nil); !failed || f.cause != want {
			t.Errorf("%s: cause %s, want %s", code, f.cause, want)
		}
	}
	if f, failed := runFailure(host.RunResponse{Result: core.RunResult{Status: core.RunStatusCompleted}}, host.ErrNotPersisted); !failed || f.cause != CauseStore {
		t.Fatalf("a Run that was not saved is the store's: %+v", f)
	}
	if _, failed := runFailure(host.RunResponse{Result: core.RunResult{Status: core.RunStatusCompleted}}, nil); failed {
		t.Fatal("a completed Run is not a failure")
	}
}

// TestContextCheckReportsAMismatch makes sure O9 can fail: a Turn whose
// prefix hash differs from its inspection is counted and described.
func TestContextCheckReportsAMismatch(t *testing.T) {
	task := reftasks.LookupTask()
	store := memoryStore()
	runner, err := host.New(WithAgents(host.Config{Store: store}, []profile.AgentProfile{{Name: task.Name, Model: task.Model, Tools: task.Tools}}...))
	if err != nil {
		t.Fatal(err)
	}
	s := testkit.NewRecord("where is order 42?", "it shipped")
	s.Set(host.ReservedPrefix+"agent", task.Name)
	var report TaskReport
	contextInspector{runner: runner, store: store}.check(context.Background(), s, []build{{messages: 1, prefix: "not-the-hash"}, {messages: 9, prefix: "x"}}, &report)
	if report.ContextTurns != 2 || report.ContextMismatches != 2 || !strings.Contains(report.ContextDetail, "not-the-hash") {
		t.Fatalf("report = %+v", report)
	}
}
