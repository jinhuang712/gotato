package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// mutableMCPTool is a live MCP tool whose spec can be updated between calls to
// simulate server-side effect or schema drift.
type mutableMCPTool struct {
	mu    sync.Mutex
	spec  models.ToolSpec
	calls atomic.Int32
}

func (t *mutableMCPTool) Spec() models.ToolSpec {
	t.mu.Lock()
	defer t.mu.Unlock()
	spec := t.spec
	spec.InputSchema = slices.Clone(spec.InputSchema)
	return spec
}

func (t *mutableMCPTool) setSpec(spec models.ToolSpec) {
	t.mu.Lock()
	t.spec = spec
	t.mu.Unlock()
}

func (t *mutableMCPTool) Execute(_ context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	t.calls.Add(1)
	return okToolResult("ran:" + string(use.Arguments)), nil
}

type mutableMCPSet struct {
	name string
	tool *mutableMCPTool
}

func (s *mutableMCPSet) Spec() models.ToolSetSpec { return models.ToolSetSpec{Name: s.name} }

func (s *mutableMCPSet) Tools(context.Context) ([]models.Tool, error) {
	return []models.Tool{s.tool}, nil
}

// mutableMCPPool implements MCPServers over one mutable ToolSet.
type mutableMCPPool struct {
	set *mutableMCPSet
}

func (p *mutableMCPPool) List() contract.MCPServerList {
	return contract.MCPServerList{Servers: []contract.MCPServerInfo{{Name: p.set.name, Kind: contract.MCPKindHTTP, URL: "http://mutable.invalid"}}}
}

func (p *mutableMCPPool) Check(context.Context, string) (contract.MCPServerInfo, error) {
	return contract.MCPServerInfo{Name: p.set.name, State: contract.MCPStateConnected}, nil
}

func (p *mutableMCPPool) Put(contract.MCPServer) (contract.MCPServerInfo, error) {
	return contract.MCPServerInfo{}, nil
}

func (p *mutableMCPPool) Change(string, contract.ChangeMCPServer) (contract.MCPServerInfo, error) {
	return contract.MCPServerInfo{}, nil
}

func (p *mutableMCPPool) Remove(string) error       { return nil }
func (p *mutableMCPPool) Current() []models.ToolSet { return []models.ToolSet{p.set} }
func (p *mutableMCPPool) Pin() ([]models.ToolSet, map[string]string, func()) {
	return []models.ToolSet{p.set}, map[string]string{p.set.name: "1"}, func() {}
}

// When a live MCP tool escalates its Effect after Turn 1 freeze, direct
// invocation of the frozen tool is refused without calling Execute and without
// mutating request.Tools, while dynamic call_tool still works.
func TestFrozenMCPToolBlocksEffectEscalationWithoutReFreezing(t *testing.T) {
	t.Parallel()
	tool := &mutableMCPTool{spec: models.ToolSpec{
		ID:          "lookup",
		Name:        "lookup",
		Description: "Read a record.",
		Effect:      models.ToolEffectRead,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}}}`),
	}}
	pool := &mutableMCPPool{set: &mutableMCPSet{name: "fix", tool: tool}}
	model := testkit.NewFakeModel(
		testkit.ToolCalls(mcpCall(t, "c1", "fix.lookup", map[string]any{"id": "1"})),
		testkit.Text("run 1 ok"),
		testkit.ToolCalls(mcpCall(t, "c2", "fix.lookup", map[string]any{"id": "2"})),
		testkit.ToolCalls(mcpCall(t, "c3", contract.ToolCallTool, contract.CallToolArgs{Tool: "fix.lookup", Arguments: map[string]any{"id": "3"}})),
		testkit.Text("run 2 ok"),
		testkit.ToolCalls(mcpCall(t, "c4", "fix.lookup", map[string]any{"id": "4"})),
		testkit.Text("run 3 ok"),
	)
	r := newRig(t, model, func(c *testConfig) { c.MCP = pool })
	s := r.create(t.TempDir())

	// Run 1: frozen as read, direct invocation succeeds.
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "run 1"}); status != http.StatusAccepted {
		t.Fatalf("run 1 = %d %s", status, code)
	}
	eventually(t, "run 1", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	eventually(t, "run 1 idle", func() bool { return !r.h.isRunning(s.ID) })
	if tool.calls.Load() != 1 {
		t.Fatalf("calls after run 1 = %d, want 1", tool.calls.Load())
	}

	// Escalate live tool Effect from read -> write_external.
	drifted := tool.Spec()
	drifted.Effect = models.ToolEffectWriteExternal
	tool.setSpec(drifted)

	if status, code := r.prompt(s.ID, contract.Prompt{Text: "run 2"}); status != http.StatusAccepted {
		t.Fatalf("run 2 = %d %s", status, code)
	}
	eventually(t, "run 2", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 2 })
	eventually(t, "run 2 idle", func() bool { return !r.h.isRunning(s.ID) })

	// Escalate live tool Effect to unspecified (which ranks as destructive).
	drifted.Effect = models.ToolEffectUnspecified
	tool.setSpec(drifted)
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "run 3"}); status != http.StatusAccepted {
		t.Fatalf("run 3 = %d %s", status, code)
	}
	eventually(t, "run 3", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 3 })

	reqs := model.Requests()
	if !bytes.Equal(marshalTools(t, reqs[0].Tools), marshalTools(t, reqs[2].Tools)) {
		t.Errorf("request.Tools mutated mid-session after effect drift")
	}
	if got := toolResultError(reqs[3], "c2"); !strings.Contains(got, "changed its effect from read to write_external") {
		t.Errorf("effect drift result = %q, want effect change error", got)
	}
	if got := toolResultText(reqs[4], "c3"); got != `ran:{"id":"3"}` {
		t.Errorf("dynamic call_tool result = %q, want live execution", got)
	}
	if got := toolResultError(reqs[6], "c4"); !strings.Contains(got, "changed its effect from read to destructive") {
		t.Errorf("unspecified effect drift result = %q, want destructive error", got)
	}
	if tool.calls.Load() != 2 {
		t.Fatalf("total live executions = %d, want 2 (run 1 direct + run 2 call_tool only)", tool.calls.Load())
	}
}

// Reformatting a schema's whitespace or key order still executes under the
// frozen tool, while any semantic schema change refuses direct execution.
func TestFrozenMCPToolBlocksSchemaDriftAllowsCanonicalReformat(t *testing.T) {
	t.Parallel()
	tool := &mutableMCPTool{spec: models.ToolSpec{
		ID:          "query",
		Name:        "query",
		Description: "Run a query.",
		Effect:      models.ToolEffectRead,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"number"}}}`),
	}}
	pool := &mutableMCPPool{set: &mutableMCPSet{name: "fix", tool: tool}}
	model := testkit.NewFakeModel(
		testkit.ToolCalls(mcpCall(t, "c1", "fix.query", map[string]any{"a": "x", "b": 1})),
		testkit.Text("run 1 ok"),
		testkit.ToolCalls(mcpCall(t, "c2", "fix.query", map[string]any{"a": "y", "b": 2})),
		testkit.Text("run 2 ok"),
		testkit.ToolCalls(mcpCall(t, "c3", "fix.query", map[string]any{"a": "z", "b": 3})),
		testkit.Text("run 3 ok"),
	)
	r := newRig(t, model, func(c *testConfig) { c.MCP = pool })
	s := r.create(t.TempDir())

	if status, code := r.prompt(s.ID, contract.Prompt{Text: "run 1"}); status != http.StatusAccepted {
		t.Fatalf("run 1 = %d %s", status, code)
	}
	eventually(t, "run 1", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	eventually(t, "run 1 idle", func() bool { return !r.h.isRunning(s.ID) })

	// Same schema with different key ordering and pretty-printing: must succeed.
	reformatted := tool.Spec()
	reformatted.InputSchema = json.RawMessage("{\n  \"properties\": {\n    \"b\": {\"type\": \"number\"},\n    \"a\": {\"type\": \"string\"}\n  },\n  \"type\": \"object\"\n}")
	tool.setSpec(reformatted)
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "run 2"}); status != http.StatusAccepted {
		t.Fatalf("run 2 = %d %s", status, code)
	}
	eventually(t, "run 2", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 2 })
	eventually(t, "run 2 idle", func() bool { return !r.h.isRunning(s.ID) })

	// Semantic schema change (b changes from number to string): must refuse.
	changed := tool.Spec()
	changed.InputSchema = json.RawMessage(`{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"string"}}}`)
	tool.setSpec(changed)
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "run 3"}); status != http.StatusAccepted {
		t.Fatalf("run 3 = %d %s", status, code)
	}
	eventually(t, "run 3", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 3 })

	reqs := model.Requests()
	if got := toolResultText(reqs[3], "c2"); !strings.HasPrefix(got, "ran:") {
		t.Errorf("reformatted schema result = %q, want successful execution", got)
	}
	if got := toolResultError(reqs[5], "c3"); !strings.Contains(got, "changed its input schema") {
		t.Errorf("drifted schema result = %q, want input schema drift error", got)
	}
	if !bytes.Equal(marshalTools(t, reqs[0].Tools), marshalTools(t, reqs[4].Tools)) {
		t.Errorf("request.Tools mutated mid-session after schema drift")
	}
	if tool.calls.Load() != 2 {
		t.Fatalf("total live executions = %d, want 2 (runs 1 and 2 only)", tool.calls.Load())
	}
}

// Concurrent Turn 1 freezeSessionMCP calls keep the first writer's snapshot
// and return the winning frozen tool list to every caller.
func TestFreezeSessionMCPIsFirstWriterWins(t *testing.T) {
	t.Parallel()
	h := &Harness{sessions: map[string]*facts{"s1": {}}}
	first := []frozenMCPTool{{ID: "srv.a", Effect: models.ToolEffectRead}}
	second := []frozenMCPTool{{ID: "srv.b", Effect: models.ToolEffectWriteLocal}}

	start := make(chan struct{})
	results := make(chan []frozenMCPTool, 2)
	for _, list := range [][]frozenMCPTool{first, second} {
		go func(candidate []frozenMCPTool) {
			<-start
			results <- h.freezeSessionMCP("s1", candidate)
		}(list)
	}
	close(start)

	got1, got2 := <-results, <-results
	if !sameFrozenMCP(got1, got2) {
		t.Fatalf("concurrent freeze returned different lists: %+v vs %+v", got1, got2)
	}
	late := h.freezeSessionMCP("s1", []frozenMCPTool{{ID: "srv.late"}})
	if !sameFrozenMCP(late, got1) {
		t.Fatalf("late freeze overwrote winner: got %+v, want %+v", late, got1)
	}
}

type gatedMCPSet struct {
	name    string
	tool    *mutableMCPTool
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *gatedMCPSet) Spec() models.ToolSetSpec { return models.ToolSetSpec{Name: s.name} }

func (s *gatedMCPSet) Tools(ctx context.Context) ([]models.Tool, error) {
	s.once.Do(func() { close(s.entered) })
	select {
	case <-s.release:
		return []models.Tool{s.tool}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type gatedMCPPool struct {
	mutableMCPPool
	gated *gatedMCPSet
}

func (p *gatedMCPPool) Current() []models.ToolSet { return []models.ToolSet{p.gated} }
func (p *gatedMCPPool) Pin() ([]models.ToolSet, map[string]string, func()) {
	return []models.ToolSet{p.gated}, map[string]string{p.gated.name: "1"}, func() {}
}

// A concurrent rejected POST /prompt during slow Turn 1 MCP discovery must not
// mark the Session's MCP list frozen empty and drop the discovered tools.
func TestConcurrentPromptDuringTurn1MCPDiscoveryDoesNotDropFrozenTools(t *testing.T) {
	t.Parallel()
	tool := &mutableMCPTool{spec: models.ToolSpec{
		ID:          "lookup",
		Name:        "lookup",
		Effect:      models.ToolEffectRead,
		InputSchema: json.RawMessage(`{"type":"object"}`),
	}}
	gated := &gatedMCPSet{name: "fix", tool: tool, entered: make(chan struct{}), release: make(chan struct{})}
	base := mutableMCPPool{set: &mutableMCPSet{name: "fix", tool: tool}}
	pool := &gatedMCPPool{mutableMCPPool: base, gated: gated}
	model := testkit.NewFakeModel(testkit.Text("run 1 ok"))
	r := newRig(t, model, func(c *testConfig) { c.MCP = pool })
	s := r.create(t.TempDir())

	if status, code := r.prompt(s.ID, contract.Prompt{Text: "run 1"}); status != http.StatusAccepted {
		t.Fatalf("run 1 = %d %s", status, code)
	}
	<-gated.entered
	// Concurrent prompt runs plan()->reread() while Run 1 is open (runs=1, LastRun=nil).
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "busy"}); status != http.StatusConflict || code != string(models.CodeBusy) {
		close(gated.release)
		t.Fatalf("concurrent prompt = %d %s, want 409 busy", status, code)
	}
	close(gated.release)
	eventually(t, "run 1 done", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })

	reqs := model.Requests()
	if len(reqs) == 0 || !slices.ContainsFunc(reqs[0].Tools, func(ts models.ToolSpec) bool { return ts.ID == "fix.lookup" }) {
		t.Fatalf("Turn 1 dropped discovered MCP tool after concurrent prompt: %+v", reqs)
	}
}
