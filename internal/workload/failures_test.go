package workload

import (
	"context"
	"errors"
	"slices"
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
	const (
		failed   = models.ToolResultStatusFailed
		blocked  = models.ToolResultStatusBlocked
		canceled = models.ToolResultStatusCanceled
	)
	cases := []struct {
		call    core.ToolEnded
		result  string
		cause   Cause
		code    models.ErrorCode
		example string
	}{
		{core.ToolEnded{ToolID: "orders.lookup", Status: failed, Code: "tool_argument_failure"},
			"tool_argument_failure: orders.lookup: arguments.id is required", CauseModel, "tool_argument_failure", ""},
		{core.ToolEnded{ToolID: "x", Status: failed, Code: "tool_resolution_failure"}, `tool_resolution_failure: unknown tool "x"; available tools: a`, CauseModel, "tool_resolution_failure", ""},
		{core.ToolEnded{ToolID: "orders.lookup", Status: failed, Executed: true}, "order 7 not found", CauseTool, "", "order 7 not found"},
		{core.ToolEnded{ToolID: "orders.lookup", Status: failed, Executed: true, Code: "tool_execution_failure"},
			"tool_execution_failure (Tool): tool panic: boom", CauseTool, "tool_execution_failure", ""},
		{core.ToolEnded{ToolID: "orders.lookup", Status: failed, Executed: true, Code: "internal_invariant"}, "internal_invariant (Core): broken", CauseGotato, "internal_invariant", ""},
		{core.ToolEnded{ToolID: "orders.lookup", Status: blocked}, "refused by policy", CauseExtension, "", ""},
		{core.ToolEnded{ToolID: "orders.lookup", Status: canceled}, "context canceled", CauseCanceled, "", ""},
		// Without a committed result, the Event alone decides the cause.
		{core.ToolEnded{ToolID: "orders.lookup", Status: failed}, "", CauseModel, "", "orders.lookup: failed"},
	}
	for _, c := range cases {
		f := toolFailure(c.call, c.result)
		if f == nil || f.Cause != c.cause || f.Code != c.code || (c.example != "" && f.message != c.example) {
			t.Errorf("%+v %q: failure %+v", c.call, c.result, f)
		}
	}
	if f := toolFailure(core.ToolEnded{Status: models.ToolResultStatusOK, Executed: true}, ""); f != nil {
		t.Fatalf("an ok result is not a failure: %+v", f)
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
		models.CodeStoreFailure:         CauseStore,
		models.CodeNotFound:             CauseStore,
		"no_such_code":                  CauseUnattributed,
	}
	for code, want := range cases {
		result := host.RunResponse{Result: core.RunResult{Status: core.RunStatusFailed, Error: models.ErrorOf(code, "x")}}
		if f := runFailure(result, nil); f == nil || f.Cause != want {
			t.Errorf("%s: failure %+v, want cause %s", code, f, want)
		}
	}
	if f := runFailure(host.RunResponse{Result: core.RunResult{Status: core.RunStatusCompleted}}, host.ErrNotPersisted); f == nil || f.Cause != CauseStore {
		t.Fatalf("a Run that was not saved is the store's: %+v", f)
	}
	if f := runFailure(host.RunResponse{Result: core.RunResult{Status: core.RunStatusCompleted}}, nil); f != nil {
		t.Fatalf("a completed Run is not a failure: %+v", f)
	}
}

// A setup that the caller canceled is the caller's, and one that failed with no
// code is the store's.
func TestSetupFailureAttribution(t *testing.T) {
	for err, want := range map[error]Cause{
		models.ErrorOf(models.CodeCanceled, "canceled"): CauseCanceled,
		models.ErrorOf(models.CodeNotFound, "gone"):     CauseStore,
		errors.New("the disk is full"):                  CauseStore,
	} {
		if f := setupFailure(err); f.Kind != KindSetup || f.Cause != want {
			t.Errorf("%v: %+v, want cause %s", err, f, want)
		}
	}
}

// Every code that a Run can fail with has a cause, so a new code is given one
// and not taken for Gotato's own.
func TestEveryErrorCodeHasACause(t *testing.T) {
	for _, code := range slices.Concat(models.ErrorCodes(), host.ErrorCodes()) {
		if causeOf(code) == CauseUnattributed {
			t.Errorf("nothing says who causes %s", code)
		}
	}
}

// A failure that nothing is known to cause still fails the report, as Gotato's
// own does.
func TestAnUnattributedFailureCountsAsGotatos(t *testing.T) {
	var report Report
	report.addTask(TaskReport{Failures: []Failure{
		{Cause: CauseUnattributed, Count: 2},
		{Cause: CauseModel, Count: 1},
	}})
	if report.GotatoFailures != 2 {
		t.Fatalf("GotatoFailures = %d, want 2", report.GotatoFailures)
	}
}

// TestContextCheckReportsAMismatch makes sure the check of a Context can fail:
// a Turn whose prefix hash differs from its inspection is counted and
// described.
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
