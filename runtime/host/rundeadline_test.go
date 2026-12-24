package host_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// deadlineProbe is a PreToolUse Extension that records the deadline of the
// Run's context when the Run reaches its first Tool call.
type deadlineProbe struct {
	mu       sync.Mutex
	deadline time.Time
	has      bool
}

func (p *deadlineProbe) Before(ctx context.Context, _ models.ToolUse) (core.PreToolDecision, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.deadline, p.has = ctx.Deadline()
	return core.PreToolDecision{}, nil
}

// runDeadline runs one Run of an Agent with the given RunTimeout under the
// caller's ctx and request, and returns how far ahead of now the Run's
// context deadline was when the Run reached its first Tool call.
func runDeadline(t *testing.T, ctx context.Context, runTimeout, requestTimeout time.Duration) (time.Duration, bool) {
	t.Helper()
	probe := &deadlineProbe{}
	runner, _ := newRunner(t, profile.AgentProfile{
		Name:       "probe",
		Model:      testkit.NewFakeModel(testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: "lookup", Arguments: []byte(`{}`)}), testkit.Text("done")),
		Tools:      []models.Tool{testkit.NewFakeTool("lookup", "found")},
		Extensions: []any{probe},
		RunTimeout: runTimeout,
	})
	start := time.Now()
	result, err := runner.Run(ctx, host.RunRequest{Prompt: "go", Timeout: requestTimeout})
	if err != nil || result.Result.Status != core.RunStatusCompleted {
		t.Fatalf("Run = %+v, %v", result.Result, err)
	}
	probe.mu.Lock()
	defer probe.mu.Unlock()
	return probe.deadline.Sub(start), probe.has
}

// A Model that ignores its ctx for longer than the core waits for a caller
// still ends its Run: the answer names the Run, and a message that came
// meanwhile is dropped with it and starts none.
func TestARunPastItsDeadlineIsAnsweredOnceItEnded(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const timeout, clings = time.Second, time.Minute
		model := &stubbornModel{started: make(chan struct{}), release: make(chan struct{})}
		runner, st := newRunner(t, profile.AgentProfile{Name: "stubborn", Model: model})
		s, err := runner.CreateSession(t.Context(), host.CreateSessionRequest{Agent: "stubborn"})
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			<-model.started
			if _, err := runner.Send(t.Context(), host.MessageRequest{SessionID: s.ID, Kind: host.MessageKindFollowUp, Text: "and this"}); err != nil {
				t.Errorf("the message: %v", err)
			}
			time.Sleep(clings)
			close(model.release)
		}()
		out, err := runner.Run(t.Context(), host.RunRequest{SessionID: s.ID, Prompt: "go", Timeout: timeout})
		if out.Result.RunID == "" || out.Result.Status != core.RunStatusDeadlineExceeded || !models.IsCode(err, models.CodeDeadlineExceeded) {
			t.Errorf("the answer = %+v, %v, want the Run that passed its deadline", out.Result, err)
		}
		synctest.Wait()
		kinds := storedKinds(t, st, s.ID)
		if count(kinds, core.EventKindRunStarted) != 1 || count(kinds, core.EventKindMessageDropped) != 1 || count(kinds, core.EventKindSessionClaimed) != 2 {
			t.Errorf("stored kinds = %v, want 1 run_started, 1 message_dropped, and the claims of the create and the Run", kinds)
		}
	})
}

// A Run of an Agent with no RunTimeout has a deadline of 30 minutes.
func TestARunHasADefaultDeadlineOf30Minutes(t *testing.T) {
	t.Parallel()
	ahead, has := runDeadline(t, context.Background(), 0, 0)
	if !has || ahead > 31*time.Minute || ahead < 29*time.Minute {
		t.Fatalf("deadline %v ahead (set %v); want about 30 minutes", ahead, has)
	}
}

// The Agent's RunTimeout replaces the default, the request's Timeout replaces
// the Agent's, and a negative RunTimeout leaves the Run without a deadline.
func TestTheAgentsRunTimeoutAndTheRequestsTimeoutOverrideTheDefault(t *testing.T) {
	t.Parallel()
	ahead, has := runDeadline(t, context.Background(), time.Hour, 0)
	if !has || ahead < 59*time.Minute || ahead > time.Hour+time.Minute {
		t.Fatalf("Agent RunTimeout: deadline %v ahead (set %v); want about 1 hour", ahead, has)
	}
	ahead, has = runDeadline(t, context.Background(), time.Hour, 5*time.Minute)
	if !has || ahead < 4*time.Minute || ahead > 6*time.Minute {
		t.Fatalf("request Timeout: deadline %v ahead (set %v); want about 5 minutes", ahead, has)
	}
	if _, has = runDeadline(t, context.Background(), -1, 0); has {
		t.Fatal("a negative RunTimeout still set a deadline")
	}
}

// A deadline on the caller's context that comes sooner wins over the default.
func TestACallersShorterDeadlineOverridesTheDefault(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	ahead, has := runDeadline(t, ctx, 0, 0)
	if !has || ahead > 2*time.Minute+time.Second {
		t.Fatalf("deadline %v ahead (set %v); want the caller's 2 minutes", ahead, has)
	}
}

type askerKey struct{}

// askerProbe is a PreToolUse Extension that records the asker a caller put
// into the ctx of Runner.Run; the Tool of the test records it too.
type askerProbe struct {
	mu     sync.Mutex
	before []string
	exec   []string
}

func (p *askerProbe) Before(ctx context.Context, _ models.ToolUse) (core.PreToolDecision, error) {
	who, _ := ctx.Value(askerKey{}).(string)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.before = append(p.before, who)
	return core.PreToolDecision{}, nil
}

// A value a caller puts into the ctx of Run reaches a PreToolUse extension and
// a Tool in that Run, and a later Run of the same Session sees its own caller's.
func TestAValueInTheCallersCtxReachesBeforeAndExecute(t *testing.T) {
	t.Parallel()
	probe := &askerProbe{}
	tool, err := models.NewFuncTool("whoami", "reports the asker", func(ctx context.Context, _ struct{}) (string, error) {
		who, _ := ctx.Value(askerKey{}).(string)
		probe.mu.Lock()
		defer probe.mu.Unlock()
		probe.exec = append(probe.exec, who)
		return who, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	call := func(id string) testkit.Script {
		return testkit.ToolCalls(models.ToolCall{ID: models.ToolCallID(id), ToolID: "whoami", Arguments: []byte(`{}`)})
	}
	runner, _ := newRunner(t, profile.AgentProfile{
		Name:       "asker",
		Model:      testkit.NewFakeModel(call("c1"), testkit.Text("one"), call("c2"), testkit.Text("two")),
		Tools:      []models.Tool{tool},
		Extensions: []any{probe},
	})
	first, err := runner.Run(context.WithValue(context.Background(), askerKey{}, "ann"), host.RunRequest{Prompt: "go"})
	if err != nil || first.Result.Status != core.RunStatusCompleted {
		t.Fatalf("first Run = %+v, %v", first.Result, err)
	}
	second, err := runner.Run(context.WithValue(context.Background(), askerKey{}, "bob"), host.RunRequest{SessionID: first.SessionID, Prompt: "again"})
	if err != nil || second.Result.Status != core.RunStatusCompleted {
		t.Fatalf("second Run = %+v, %v", second.Result, err)
	}
	probe.mu.Lock()
	defer probe.mu.Unlock()
	if got := strings.Join(probe.before, ","); got != "ann,bob" {
		t.Fatalf("Before saw %q, want ann,bob", got)
	}
	if got := strings.Join(probe.exec, ","); got != "ann,bob" {
		t.Fatalf("Execute saw %q, want ann,bob", got)
	}
}

// A Run that outlasts its deadline settles as deadline_exceeded.
func TestARunPastItsRunTimeoutSettlesAsDeadlineExceeded(t *testing.T) {
	t.Parallel()
	model := testkit.NewFuncModel(func(ctx context.Context, _ models.ModelRequest) (testkit.Script, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	runner, _ := newRunner(t, profile.AgentProfile{Name: "slow", Model: model, RunTimeout: 50 * time.Millisecond})
	result, err := runner.Run(context.Background(), host.RunRequest{Prompt: "go"})
	if err == nil || result.Result.Status != core.RunStatusDeadlineExceeded {
		t.Fatalf("Run = %+v, %v; want deadline_exceeded", result.Result, err)
	}
}

// A negative Timeout is refused: it must not remove the Agent's RunTimeout,
// which an expired remaining time computed by the caller would do.
func TestANegativeRequestTimeoutIsRefused(t *testing.T) {
	t.Parallel()
	runner, _ := newRunner(t, profile.AgentProfile{Name: "a", Model: testkit.EchoModel{}, RunTimeout: time.Minute})
	_, err := runner.Run(context.Background(), host.RunRequest{Prompt: "go", Timeout: -time.Second})
	var re *models.RuntimeError
	if !errors.As(err, &re) || re.Code != models.CodeInvalidArgument || !re.NotRun {
		t.Fatalf("Run with a negative Timeout = %v, want invalid_argument and not run", err)
	}
}
