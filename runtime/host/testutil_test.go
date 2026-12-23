package host_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// The Session metadata keys the Runner owns, as a client reads them from a Record.
const (
	metaAgentKey       = host.ReservedPrefix + "agent"
	metaCacheKeyKey    = host.ReservedPrefix + "cache_key"
	metaToolKeyPrefix  = host.ReservedPrefix + "tool."
	metaInstructionKey = host.ReservedPrefix + "instruction"
	metaCeilingKey     = host.ReservedPrefix + "compact_ceiling"
)

// registry registers each AgentProfile inline.
func registry(tb testing.TB, agents ...profile.AgentProfile) *profile.Registry {
	tb.Helper()
	reg := profile.NewRegistry(nil)
	for _, a := range agents {
		if err := reg.RegisterAgentProfileInline(a); err != nil {
			tb.Fatal(err)
		}
	}
	return reg
}

// runnerOf builds a Runner and closes it with the test.
func runnerOf(t *testing.T, cfg host.Config) *host.Runner {
	t.Helper()
	runner, err := host.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	return runner
}

func newRunner(t *testing.T, specs ...profile.AgentProfile) (*host.Runner, store.Store) {
	t.Helper()
	return newRunnerWith(t, nil, specs...)
}

// noWarm keeps no warm copy of a Session, so the next Run loads it.
func noWarm(cfg *host.Config) { cfg.Warm = host.WarmPolicy{TTL: -1} }

// newRunnerWith is newRunner with a hook that sets the Config.
func newRunnerWith(t *testing.T, mutate func(*host.Config), specs ...profile.AgentProfile) (*host.Runner, store.Store) {
	t.Helper()
	st := testkit.MemStore()
	if len(specs) == 0 {
		specs = []profile.AgentProfile{{Name: "echo", Model: testkit.EchoModel{}, ModelName: "echo"}}
	}
	cfg := host.Config{Store: st, Profiles: registry(t, specs...), DefaultAgent: specs[0].Name}
	if mutate != nil {
		mutate(&cfg)
	}
	runner, err := host.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return runner, st
}

// newRunnerOn is newRunner on the given store, with a short liveness, closed
// with the test.
func newRunnerOn(t *testing.T, st store.Store, agent profile.AgentProfile, mutate ...func(*host.Config)) *host.Runner {
	t.Helper()
	cfg := host.Config{Store: st, Profiles: registry(t, agent), DefaultAgent: agent.Name, Heartbeat: host.Heartbeat{TTL: time.Second, Wait: 30 * time.Millisecond}}
	for _, m := range mutate {
		m(&cfg)
	}
	return runnerOf(t, cfg)
}

func waitChan(t *testing.T, what string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(testkit.HangLimit):
		t.Fatalf("waited %s in vain for %s", testkit.HangLimit, what)
	}
}

type stranger struct{}

func refused(ctx context.Context) bool { return ctx.Value(stranger{}) != nil }

func runOn(t *testing.T, runner *host.Runner, id, prompt string) host.RunResponse {
	t.Helper()
	result, err := runner.Run(context.Background(), host.RunRequest{SessionID: id, Prompt: prompt})
	if err != nil || result.Result.Status != core.RunStatusCompleted {
		t.Fatalf("Run %q = %+v, %v", prompt, result.Result, err)
	}
	return result
}

// steadyLiveness is for a test that is not about a row expiring. A Runner
// refuses a write once its last renewal is older than 4/5 of the TTL
// (Runner.guard), so with fastLiveness's 150 ms a renewal tick that a loaded
// machine runs 40 ms late fails a Run with "liveness row may have expired".
// Only a test that waits for a row to expire, or pauses the renewals, uses
// fastLiveness.
var steadyLiveness = host.Heartbeat{TTL: 5 * time.Second, Wait: 3 * time.Second}

// isInstance reports whether got is the name of the Instance that was
// configured with label: the label and the per-start suffix.
func isInstance(got, label string) bool {
	suffix, ok := strings.CutPrefix(got, label+"-")
	return ok && len(suffix) == 8
}

func instanceRunner(t *testing.T, st store.Store, instance string, model models.Model, liveness host.Heartbeat) *host.Runner {
	t.Helper()
	return runnerOf(t, host.Config{
		Store: st, Instance: instance, Heartbeat: liveness,
		Bounds:   host.Bounds{Queue: host.QueuePolicyWait},
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: model}), DefaultAgent: "echo",
	})
}

// holdAtTheEnd holds a Run after it has settled and before its live Session
// stops taking messages, once: the last moment a message is accepted as queued
// by a Run that no longer takes any.
type holdAtTheEnd struct {
	reached chan struct{}
	proceed chan struct{}
	once    sync.Once
}

func newHold() *holdAtTheEnd {
	return &holdAtTheEnd{reached: make(chan struct{}), proceed: make(chan struct{})}
}

func (h *holdAtTheEnd) hook() {
	h.once.Do(func() {
		close(h.reached)
		<-h.proceed
	})
}

// settledRun is a Run held after it has settled.
type settledRun struct {
	runner *host.Runner
	id     string
	hold   *holdAtTheEnd
	done   chan host.RunResponse
}

// holdBeforeReleaseOn is holdBeforeRelease over the given Store.
func holdBeforeReleaseOn(t *testing.T, st store.Store) settledRun {
	t.Helper()
	runner := runnerOf(t, host.Config{
		Store:    st,
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo",
	})
	hold := newHold()
	runner.SetBeforeRelease(hold.hook)
	s, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	id := s.ID
	done := make(chan host.RunResponse, 1)
	go func() {
		result, _ := runner.Run(context.Background(), host.RunRequest{SessionID: id, Prompt: "hello"})
		done <- result
	}()
	select {
	case <-hold.reached:
	case <-time.After(5 * time.Second):
		t.Fatal("the Run never reached the end")
	}
	return settledRun{runner: runner, id: id, hold: hold, done: done}
}

func texts(messages []models.Message) []string {
	out := make([]string, 0, len(messages))
	for _, m := range messages {
		out = append(out, string(m.Role)+":"+models.TextOf(m))
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// startRun runs a prompt on the Session in the background.
func startRun(t *testing.T, runner *host.Runner, id, prompt string) chan host.RunResponse {
	t.Helper()
	done := make(chan host.RunResponse, 1)
	go func() {
		result, err := runner.Run(context.Background(), host.RunRequest{SessionID: id, Prompt: prompt})
		if err != nil {
			t.Errorf("Run: %v", err)
		}
		done <- result
	}()
	return done
}

func settled(t *testing.T, done chan host.RunResponse) host.RunResponse {
	t.Helper()
	select {
	case result := <-done:
		return result
	case <-time.After(5 * time.Second):
		t.Fatal("the Run did not settle")
		return host.RunResponse{}
	}
}

// runBehindAHeldOne is a Session with a Run held in its model call for the
// whole test, and the response of a second Run, which waits for the Session.
func runBehindAHeldOne(t *testing.T) (runner *host.Runner, id string, queued chan host.RunResponse) {
	t.Helper()
	model := testkit.NewFakeModel(testkit.Text("slow"))
	block := make(chan struct{})
	model.Block = block
	runner = runnerOf(t, host.Config{
		Store:    testkit.MemStore(),
		Profiles: registry(t, profile.AgentProfile{Name: "slow", Model: model}), DefaultAgent: "slow",
		Bounds: host.Bounds{Queue: host.QueuePolicyWait}, Admitter: host.Limits{MaxActiveRuns: 4},
	})
	t.Cleanup(func() { close(block) })
	ctx := context.Background()
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "slow"})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "first"}) }()
	testkit.Eventually(t, "a model call", func() bool { return model.Calls() == 1 })
	queued = make(chan host.RunResponse, 1)
	go func() {
		response, _ := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "second"})
		queued <- response
	}()
	testkit.Eventually(t, "two active Runs", func() bool { return runner.ActiveRuns() == 2 })
	return runner, s.ID, queued
}

func transcriptOf(t *testing.T, runner *host.Runner, id string) []string {
	t.Helper()
	rcd, err := runner.Record(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return texts(rcd.Messages)
}

func messageRunner(t *testing.T, st store.Store, instance, address string, model models.Model) *host.Runner {
	t.Helper()
	return runnerOf(t, host.Config{
		Store: st, Instance: instance, Address: address, Heartbeat: steadyLiveness, Bounds: host.Bounds{Queue: host.QueuePolicyWait},
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: model}), DefaultAgent: "echo",
	})
}

// streamingRunner is the instance name over st, whose streams look in the store
// every poll, or never when poll is negative.
func streamingRunner(t *testing.T, name string, st store.Store, poll time.Duration) *host.Runner {
	t.Helper()
	return runnerOf(t, host.Config{
		Store: st, Instance: name, StreamPoll: poll,
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}, ToolSources: []core.ToolSource{toolList{testkit.NewFakeTool("probe", "ok")}}}), DefaultAgent: "echo",
	})
}
