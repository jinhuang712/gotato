package host_test

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/models/wiretest"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

type callerKey struct{}

// refusingStore refuses the reads of the caller "mallory", as a store wrapper
// that authorizes by the request's context does, and pauses the first Load of
// anyone else.
type refusingStore struct {
	parts

	entered, proceed chan struct{}
	block            atomic.Bool
}

func (s *refusingStore) refused(ctx context.Context) bool { return ctx.Value(callerKey{}) == "mallory" }

func (s *refusingStore) Load(ctx context.Context, id string) (record.Loaded, error) {
	if s.refused(ctx) {
		return record.Loaded{}, record.ErrNotFound
	}
	if s.block.CompareAndSwap(true, false) {
		close(s.entered)
		select {
		case <-s.proceed:
		case <-ctx.Done():
			return record.Loaded{}, ctx.Err()
		}
	}
	return s.parts.Load(ctx, id)
}

func (s *refusingStore) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	if s.refused(ctx) {
		return nil, record.ErrNotFound
	}
	return s.parts.Log(ctx, id, after, limit)
}

// AbortSession asks the store whatever stage the Run is in: a caller the store
// refuses cannot stop a Run that is still loading its Record, as it cannot
// stop one that has a live Session.
func TestAbortSessionAuthorizesWhileTheRunIsLoading(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := &refusingStore{parts: partsOf(memStore()), entered: make(chan struct{}), proceed: make(chan struct{})}
	r, err := host.New(host.Config{Store: asStore(store), Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(ctx) })
	rec, err := r.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	store.block.Store(true)
	done := make(chan error, 1)
	go func() {
		_, runErr := r.Run(ctx, host.RunRequest{SessionID: rec.ID, Prompt: "owner request"})
		done <- runErr
	}()
	<-store.entered
	abortErr := r.AbortSession(context.WithValue(ctx, callerKey{}, "mallory"), rec.ID)
	close(store.proceed)
	if runErr := <-done; runErr != nil {
		t.Fatalf("the owner's Run was stopped by a refused caller: %v", runErr)
	}
	if !errors.Is(abortErr, record.ErrNotFound) {
		t.Fatalf("AbortSession by a refused caller = %v, want not_found", abortErr)
	}
}

// resolvingSet is a ToolSet that blocks while it resolves, as one that dials a
// remote server does, and hands the context it was given to the test.
type resolvingSet struct {
	entered chan context.Context
	release chan struct{}
}

func (resolvingSet) Spec() models.ToolSetSpec { return models.ToolSetSpec{Name: "resolving"} }

func (s resolvingSet) Tools(ctx context.Context) ([]models.Tool, error) {
	s.entered <- ctx
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.release:
		return nil, nil
	}
}

// startResolving starts a Run whose ToolSet blocks and returns once the
// ToolSet is resolving.
func startResolving(t *testing.T) (*host.Runner, string, context.Context, chan error, resolvingSet) {
	t.Helper()
	set := resolvingSet{entered: make(chan context.Context, 1), release: make(chan struct{})}
	r, err := host.New(host.Config{Store: memStore(), Profiles: registry(t, profile.AgentProfile{Name: "slow", Model: testkit.EchoModel{}, ToolSets: []profile.ToolSet{{Set: set}}}), DefaultAgent: "slow"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(context.Background()) })
	rec, err := r.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "slow"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, e := r.Run(context.Background(), host.RunRequest{SessionID: rec.ID, Prompt: "start"})
		done <- e
	}()
	return r, rec.ID, <-set.entered, done, set
}

func TestStreamRunAdmittedDoesNotWaitForSlowToolSet(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	set := resolvingSet{entered: make(chan context.Context, 1), release: make(chan struct{})}
	agent := profile.AgentProfile{Name: "slow", Model: testkit.EchoModel{}, ToolSets: []profile.ToolSet{{Set: set}}}
	r, err := host.New(host.Config{Store: memStore(), Profiles: registry(t, agent), DefaultAgent: agent.Name})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(context.Background()) })
	rec, err := r.CreateSession(ctx, host.CreateSessionRequest{Agent: agent.Name})
	if err != nil {
		t.Fatal(err)
	}
	admitted, started := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		out, err := r.StreamRunAdmitted(ctx, host.RunRequest{SessionID: rec.ID, Prompt: "start"}, func() {
			close(admitted)
		}, func(event core.Event) error {
			if event.Kind() == core.EventKindRunStarted {
				close(started)
			}
			return nil
		})
		if err == nil && out.Result.Status != core.RunStatusCompleted {
			err = fmt.Errorf("Run status = %s, want completed", out.Result.Status)
		}
		done <- err
	}()
	select {
	case <-set.entered:
	case <-ctx.Done():
		t.Fatal("the ToolSet did not start resolving")
	}
	select {
	case <-admitted:
	case <-ctx.Done():
		t.Fatal("admitted did not fire while Tools was blocked")
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("RunStarted did not arrive while Tools was blocked")
	}
	close(set.release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("the Run did not finish after releasing Tools")
	}
}

// TestAbortCancelsToolSetResolution: an Abort reaches the ToolSet that is resolving.
func TestAbortCancelsToolSetResolution(t *testing.T) {
	t.Parallel()
	r, id, resolving, done, set := startResolving(t)
	if err := r.AbortSession(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	canceled := resolving.Err()
	close(set.release)
	if err := <-done; !models.IsCode(err, models.CodeCanceled) {
		t.Fatalf("the aborted Run ended with %v, want canceled", err)
	}
	if canceled == nil {
		t.Fatal("Abort returned while the ToolSet's context was still live")
	}
}

// TestDrainCancelsToolSetResolution: a Drain whose grace ends stops the ToolSet that is resolving.
func TestDrainCancelsToolSetResolution(t *testing.T) {
	t.Parallel()
	r, _, resolving, done, set := startResolving(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_ = r.Drain(ctx)
	canceled := resolving.Err()
	close(set.release)
	if err := <-done; !models.IsCode(err, models.CodeCanceled) {
		t.Fatalf("the drained Run ended with %v, want canceled", err)
	}
	if canceled == nil {
		t.Fatal("Drain ended while the ToolSet's context was still live")
	}
}

// These tests run a Runner with a wire.Client Agent against models/wiretest: the
// Phase 10 exit item "an overflow in each provider's form compacts and sends
// again", and the same for a Session past its ceiling. The fake refuses a
// request past its window in each provider's own words and status.

// wireSetup is a wire API, its path on the fake endpoint and the model that
// speaks it. The window is unknown: the tests set the ceiling in the policy.
type wireSetup struct {
	wire  wire.API
	path  string
	model models.ModelConfig
}

func unknownWindow(name string) models.ModelConfig {
	return models.ModelConfig{Name: name, Facts: models.ModelFacts{Window: models.WindowUnknown()}}
}

var fakeModelWires = []struct {
	name   string
	config wireSetup
}{
	{wiretest.APIAnthropic, wireSetup{wire.AnthropicMessages{}, "/v1/messages", unknownWindow("claude-sonnet-5-5")}},
	{wiretest.APIResponses, wireSetup{wire.Responses{}, "/v1/responses", unknownWindow("gpt-6.1-sol")}},
	{wiretest.APIChat, wireSetup{wire.ChatCompletions{}, "/v1/chat/completions", unknownWindow("chat-model")}},
	{wiretest.APIGemini, wireSetup{wire.Gemini{}, "/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse", unknownWindow("gemini-2.5-flash")}},
}

func modelRunner(t *testing.T, setup wireSetup, fake *wiretest.Server, policy compaction.Compactor) *host.Runner {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	client, err := wire.New(setup.wire, wire.Connection{Endpoint: server.URL + setup.path, APIKey: "k"}, setup.model,
		wire.WithRetry(wire.Retry{Max: wire.DefaultRetry.Max, Backoff: time.Millisecond}))
	if err != nil {
		t.Fatal(err)
	}
	runner, err := host.New(host.Config{Store: memStore(), Profiles: registry(t, profile.AgentProfile{Name: "fake", Model: client, Compact: policy}), DefaultAgent: "fake"})
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

// compactions returns why each compaction of a Session ran.
func compactions(t *testing.T, runner *host.Runner, id string) []core.CompactionWhy {
	t.Helper()
	events, err := runner.Events(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []core.CompactionWhy
	for _, event := range events {
		if ended, ok := event.(core.CompactionEnded); ok {
			out = append(out, ended.Why)
		}
	}
	return out
}

// describe lists what the fake answered, without the bodies.
func describe(requests []wiretest.Request) string {
	var out []string
	for _, r := range requests {
		out = append(out, fmt.Sprintf("%s/%d/%dB", r.Outcome, r.Status, len(r.Body)))
	}
	return strings.Join(out, " ")
}

// prompt is a user Message of about 20 KB, past the 1K tokens a Segment keeps
// of one, so a compaction makes the Context smaller.
func prompt(word string) string { return word + " " + strings.Repeat(word+" ", 3000) }

func TestOverflowOnEachWireAPICompactsAndSendsAgainOnce(t *testing.T) {
	t.Parallel()
	for _, wireAPI := range fakeModelWires {
		t.Run(wireAPI.name, func(t *testing.T) {
			// A window that holds three exchanges of this size and not four, and no
			// ceiling: the refusal is the only thing that says the Context is too long.
			fake := wiretest.New(wiretest.WithWindow(33_000))
			runner := modelRunner(t, wireAPI.config, fake, compaction.Compactor{CeilingTokens: -1})
			ctx := context.Background()
			id := ""
			for _, word := range []string{"alpha", "bravo", "charlie"} {
				result, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: prompt(word)})
				if err != nil || result.Result.Status != core.RunStatusCompleted {
					t.Fatalf("%s: %+v, %v", word, result, err)
				}
				id = result.SessionID
			}
			before := len(fake.Requests())
			result, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: prompt("delta")})
			if err != nil || result.Result.Status != core.RunStatusCompleted || !strings.HasPrefix(result.FinalText, "fake: delta") {
				t.Fatalf("delta: %+v, %v", result, err)
			}
			requests := fake.Requests()[before:]
			if len(requests) != 2 || requests[0].Outcome != "refused" || requests[0].Status != 400 || requests[1].Outcome != "ok" {
				t.Fatalf("requests of the Run: %s", describe(requests))
			}
			if len(requests[1].Body) >= len(requests[0].Body) {
				t.Errorf("the request sent again is not smaller: %d bytes after %d", len(requests[1].Body), len(requests[0].Body))
			}
			if got := compactions(t, runner, id); len(got) != 1 || got[0] != core.CompactionWhyOverflow {
				t.Fatalf("compactions = %v, want one overflow", got)
			}
			if !strings.Contains(string(requests[1].Body), "delta") {
				t.Error("the prompt of the Run is not in the request sent again")
			}
		})
	}
}

func TestASecondRefusalInTheSameTurnEndsTheRunWithContextOverflowOnEachWireAPI(t *testing.T) {
	t.Parallel()
	for _, wireAPI := range fakeModelWires {
		t.Run(wireAPI.name, func(t *testing.T) {
			fake := wiretest.New()
			runner := modelRunner(t, wireAPI.config, fake, compaction.Compactor{CeilingTokens: -1})
			ctx := context.Background()
			// Two Runs of history: the compaction keeps the latest Run before the
			// one that starts as its tail, and closes the Run before that.
			first, err := runner.Run(ctx, host.RunRequest{Prompt: prompt("alpha")})
			if err == nil {
				first, err = runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: prompt("bravo")})
			}
			if err != nil {
				t.Fatal(err)
			}
			// The directive makes the fake refuse every time, as a window the history
			// cannot get under would.
			result, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "charlie [quirk:overflow]"})
			if !models.IsCode(err, models.CodeContextOverflow) || result.Result.Status != core.RunStatusFailed {
				t.Fatalf("result = %+v, err = %v", result, err)
			}
			if n := len(fake.Requests()); n != 4 {
				t.Fatalf("%d requests (%s), compactions %v, err %v", n, describe(fake.Requests()), compactions(t, runner, first.SessionID), err)
			}
		})
	}
}

func TestPastTheCeilingCompactsBeforeAnyRequestOnEachWireAPI(t *testing.T) {
	t.Parallel()
	for _, wireAPI := range fakeModelWires {
		t.Run(wireAPI.name, func(t *testing.T) {
			fake := wiretest.New()
			runner := modelRunner(t, wireAPI.config, fake, compaction.Compactor{CeilingTokens: 12_000})
			ctx := context.Background()
			id := ""
			for _, word := range []string{"alpha", "bravo", "charlie", "delta", "echo"} {
				result, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: prompt(word)})
				if err != nil || result.Result.Status != core.RunStatusCompleted {
					t.Fatalf("%s: %+v, %v", word, result, err)
				}
				id = result.SessionID
			}
			got := compactions(t, runner, id)
			if len(got) == 0 {
				t.Fatal("the Session never compacted")
			}
			for _, why := range got {
				if why != core.CompactionWhyPastCeiling {
					t.Errorf("compactions = %v, want only past_ceiling", got)
				}
			}
			for i, request := range fake.Requests() {
				if request.Outcome != "ok" {
					t.Errorf("request %d was %s: a compaction past the ceiling comes before the request", i, request.Outcome)
				}
			}
		})
	}
}

// A provider that says the window ran out in the middle of the reply (Claude
// stops with model_context_window_exceeded, OpenAI sends an error event) ends
// the Run with context_overflow today: the loop compacts and sends again only
// for a request refused before any output, because a reply that has begun
// cannot be taken back (TODO.md, "Does every refusal as too long reach the
// Loop before any output?"). The text received stays as a Cut-off reply.
func TestAnOverflowInTheMiddleOfAReplyEndsTheRunAndKeepsTheCutOffTextOnEachWireAPI(t *testing.T) {
	t.Parallel()
	for _, wireAPI := range fakeModelWires {
		t.Run(wireAPI.name, func(t *testing.T) {
			fake := wiretest.New()
			runner := modelRunner(t, wireAPI.config, fake, compaction.Compactor{CeilingTokens: -1})
			ctx := context.Background()
			id := ""
			for _, word := range []string{"alpha", "bravo", "charlie"} {
				result, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: prompt(word)})
				if err != nil {
					t.Fatal(err)
				}
				id = result.SessionID
			}
			before := len(fake.Requests())
			result, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "delta [quirk:overflow-midstream]"})
			if !models.IsCode(err, models.CodeContextOverflow) || result.Result.Status != core.RunStatusFailed {
				t.Fatalf("delta: %+v, %v", result, err)
			}
			if requests := fake.Requests()[before:]; len(requests) != 1 || requests[0].Outcome != "overflow-midstream" {
				t.Fatalf("requests of the Run: %s", describe(requests))
			}
			events, err := runner.Events(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			cut := 0
			for _, event := range events {
				if _, ok := event.(core.ReplyCutOff); ok {
					cut++
				}
			}
			if cut != 1 {
				t.Errorf("the text received before the overflow is not kept as a cut-off reply (%d reply_cut_off Events)", cut)
			}
			if got := compactions(t, runner, id); len(got) != 0 {
				t.Errorf("compactions = %v", got)
			}
		})
	}
}

func TestRunnerKeysEachSessionsPromptCache(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("a"), testkit.Text("b"), testkit.Text("c"))
	runner, _ := newRunner(t, profile.AgentProfile{Name: "echo", Model: model})
	ctx := context.Background()
	first, err := runner.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "two"}); err != nil {
		t.Fatal(err)
	}
	other, err := runner.Run(ctx, host.RunRequest{Prompt: "three"})
	if err != nil {
		t.Fatal(err)
	}
	requests := model.Requests()
	if len(requests) != 3 {
		t.Fatalf("model calls = %d, want 3", len(requests))
	}
	// One stable key per Session, and never the raw Session ID.
	want := host.CacheKey(first.SessionID)
	if requests[0].CacheKey != want || requests[1].CacheKey != want ||
		requests[2].CacheKey != host.CacheKey(other.SessionID) || requests[2].CacheKey == want ||
		strings.Contains(want, first.SessionID) {
		t.Fatalf("cache keys = %q, %q, %q; want %q twice, then another", requests[0].CacheKey, requests[1].CacheKey, requests[2].CacheKey, want)
	}
}

func TestForkKeepsTheParentsCacheKey(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("a"), testkit.Text("b"), testkit.Text("c"))
	runner, st := newRunner(t, profile.AgentProfile{Name: "echo", Model: model})
	ctx := context.Background()
	parent, err := runner.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := runner.Fork(ctx, host.ForkRequest{SessionID: parent.SessionID})
	if err != nil {
		t.Fatal(err)
	}
	grandchild, err := runner.Fork(ctx, host.ForkRequest{SessionID: child.ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{child.ID, grandchild.ID} {
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "branch"}); err != nil {
			t.Fatal(err)
		}
	}
	// A fork starts with its parent's history, so it reads the parent's cached
	// prefix: every generation carries the first parent's key.
	want := host.CacheKey(parent.SessionID)
	for i, request := range model.Requests() {
		if request.CacheKey != want {
			t.Fatalf("request %d cache key = %q, want the parent's %q", i, request.CacheKey, want)
		}
	}
	stored, err := store.View(ctx, st.Records, grandchild.ID)
	if err != nil {
		t.Fatal(err)
	}
	if key, _ := stored.Get(metaCacheKeyKey); key != want {
		t.Fatalf("stored %s = %q, want %q", metaCacheKeyKey, key, want)
	}
}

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

// peekingModel calls a tool on its first call, and on its second reads the
// store to see what the Run has written so far.
type peekingModel struct {
	store store.Store
	mu    sync.Mutex
	id    string
	calls int
	seen  []models.Message
}

func (m *peekingModel) Stream(ctx context.Context, _ models.ModelRequest) (models.ModelStream, error) {
	m.mu.Lock()
	m.calls++
	call, id := m.calls, m.id
	m.mu.Unlock()
	if call == 1 {
		return testkit.NewFakeModel(testkit.ToolCalls(models.ToolCall{ID: "call-1", ToolID: "lookup", Arguments: []byte(`{}`)})).Stream(ctx, models.ModelRequest{})
	}
	stored, err := store.Open(ctx, m.store.Records, id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.seen = stored.Messages()
	m.mu.Unlock()
	return testkit.NewFakeModel(testkit.Text("done")).Stream(ctx, models.ModelRequest{})
}

// Config states nothing: no window, no retention, no sampling.
func (m *peekingModel) Config() models.ModelConfig { return models.ModelConfig{} }

func TestEveryStepIsStoredBeforeTheNext(t *testing.T) {
	t.Parallel()
	store := memStore()
	model := &peekingModel{store: store}
	runner, err := host.New(host.Config{Store: store, Profiles: registry(t, profile.AgentProfile{
		Name: "lookup", Model: model, Tools: []models.Tool{testkit.NewFakeTool("lookup", "found")},
	}), DefaultAgent: "lookup"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "lookup"})
	if err != nil {
		t.Fatal(err)
	}
	model.id = s.ID
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "find it"}); err != nil {
		t.Fatal(err)
	}
	// Before the second model call, the store held the prompt, the reply
	// that called the tool, and the tool's result.
	if len(model.seen) != 3 || model.seen[2].ToolResult == nil || model.seen[2].ToolResult.CallID != "call-1" || models.TextOf(model.seen[2]) != "found" {
		t.Fatalf("the store held %+v before the second model call", model.seen)
	}
}

// crashingStore fails every write, and every renewal of the instance's
// Liveness row, once a write has held a tool_started Entry, as the
// instance's death right after a tool starts would.
type crashingStore struct {
	parts

	mu      sync.Mutex
	crashed bool
}

func (s *crashingStore) Beat(ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
	s.mu.Lock()
	crashed := s.crashed
	s.mu.Unlock()
	if crashed {
		return context.Canceled
	}
	return s.parts.Beat(ctx, row, ttl)
}

func (s *crashingStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, summary record.Header) error {
	s.mu.Lock()
	crashed := s.crashed
	for _, entry := range entries {
		if entry.Kind == core.EventKindToolStarted {
			s.crashed = true
		}
	}
	s.mu.Unlock()
	if crashed {
		return context.Canceled
	}
	return s.parts.Append(ctx, id, after, entries, summary)
}

func TestACrashDuringAToolIsAnsweredOnTheNextRun(t *testing.T) {
	t.Parallel()
	backing := memStore()
	agent := func(model models.Model) profile.AgentProfile {
		return profile.AgentProfile{Name: "lookup", Model: model, Tools: []models.Tool{testkit.NewFakeTool("lookup", "found")}}
	}
	// A short TTL lets the crashed instance's row expire quickly. The instance
	// that takes over is alive, so its TTL is long.
	crashLiveness := host.Heartbeat{TTL: 100 * time.Millisecond, Wait: 2 * time.Second}
	crashing, err := host.New(host.Config{Store: asStore(&crashingStore{parts: partsOf(backing)}), Heartbeat: crashLiveness, Profiles: registry(t, agent(testkit.NewFakeModel(testkit.ToolCalls(models.ToolCall{ID: "call-1", ToolID: "lookup", Arguments: []byte(`{}`)})))), DefaultAgent: agent(testkit.NewFakeModel(testkit.ToolCalls(models.ToolCall{ID: "call-1", ToolID: "lookup", Arguments: []byte(`{}`)}))).Name})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s, err := crashing.CreateSession(ctx, host.CreateSessionRequest{Agent: "lookup"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := crashing.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "find it"}); err == nil {
		t.Fatal("the Run succeeded on a store that stopped writing")
	}

	// Another instance takes the Session over.
	model := testkit.NewFakeModel(testkit.Text("sorry, let me retry"))
	next, err := host.New(host.Config{Store: backing, Heartbeat: host.Heartbeat{TTL: steadyLiveness.TTL, Wait: 2 * time.Second}, Profiles: registry(t, agent(model)), DefaultAgent: agent(model).Name})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := next.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "did it work?"}); err != nil {
		t.Fatal(err)
	}
	request, _ := model.LastRequest()
	var answer *models.ToolResult
	for _, message := range request.Messages {
		if message.ToolResult != nil && message.ToolResult.CallID == "call-1" {
			answer = message.ToolResult
		}
	}
	if answer == nil || answer.SafeError != record.StoppedToolResult {
		t.Fatalf("the next request answered call-1 with %+v, want the stopped answer", answer)
	}
	view, err := next.Record(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	runs := view.Runs
	if len(runs) != 2 || runs[0].Error != "interrupted" || runs[1].Status != core.RunStatusCompleted {
		t.Fatalf("runs = %+v, want the crashed Run ended as interrupted", runs)
	}
}

// A compacted Session that goes on and is loaded by another instance builds
// the same Context as before the reload (ROADMAP Phase 4).
func TestCompactAppendReloadKeepsTheContext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := memStore()
	first, err := host.New(host.Config{Store: store, Instance: "instance-a", Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	s, err := first.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	for _, prompt := range []string{"one", "two", "three"} {
		if _, err := first.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: prompt}); err != nil {
			t.Fatal(err)
		}
	}
	if result, err := first.Compact(ctx, s.ID, compaction.CompactConfig{KeepMessages: 2}); err != nil || !result.Replaced {
		t.Fatalf("Compact = %+v, %v", result, err)
	}
	if _, err := first.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "four"}); err != nil {
		t.Fatal(err)
	}
	before, err := first.Inspect(ctx, s.ID, host.InspectConfig{})
	if err != nil {
		t.Fatal(err)
	}
	_ = first.Close(ctx)

	second, err := host.New(host.Config{Store: store, Instance: "instance-b", Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	after, err := second.Inspect(ctx, s.ID, host.InspectConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if after.PrefixHash != before.PrefixHash || after.SelectedMessages != before.SelectedMessages {
		t.Fatalf("after the reload: prefix %s with %d messages, before %s with %d", after.PrefixHash, after.SelectedMessages, before.PrefixHash, before.SelectedMessages)
	}
	if before.SelectedMessages != 8 {
		t.Fatalf("the compacted Session holds %d messages, want the Segment's four, the kept two, and the last Run's two", before.SelectedMessages)
	}
}
