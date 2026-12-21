package harness

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/mcppool"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/harness/sandbox"
	"github.com/jinhuang712/gotato/harness/web"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type cloudRegistrySource struct {
	ruleText string
}

func (s cloudRegistrySource) Load(workspace string) (registry.WorkspaceData, error) {
	return registry.WorkspaceData{
		Stamp: "v1:" + workspace,
		Rules: []registry.RuleDoc{{Layer: registry.LayerWorkspace, Path: "db://rules/" + workspace, Text: s.ruleText}},
	}, nil
}

type cloudMCPStore struct {
	mu      sync.Mutex
	servers map[string]contract.MCPServer
}

func (s *cloudMCPStore) Load() (map[string]contract.MCPServer, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.servers), nil, nil
}

func (s *cloudMCPStore) Put(srv contract.MCPServer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.servers == nil {
		s.servers = map[string]contract.MCPServer{}
	}
	s.servers[srv.Name] = srv
	return nil
}

func (s *cloudMCPStore) Change(string, contract.ChangeMCPServer) error { return nil }
func (s *cloudMCPStore) Remove(name string) error {
	s.mu.Lock()
	delete(s.servers, name)
	s.mu.Unlock()
	return nil
}

type cloudRemoteExec struct {
	mu      sync.Mutex
	spilled map[string][]byte
	tasks   []sandbox.Task
	closed  atomic.Bool
}

func (e *cloudRemoteExec) Run(_ context.Context, req sandbox.ExecRequest, out io.Writer) (sandbox.ExecResult, error) {
	if req.Workspace != "microvm://tenant-1/repo" {
		return sandbox.ExecResult{ExitCode: 1}, fmt.Errorf("unexpected workspace %q", req.Workspace)
	}
	for i := range 2200 {
		_, _ = fmt.Fprintf(out, "remote-row-%d\n", i+1)
	}
	return sandbox.ExecResult{}, nil
}

func (e *cloudRemoteExec) SpillOutput(_ context.Context, _ models.SessionID, name string, data []byte) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.spilled == nil {
		e.spilled = map[string][]byte{}
	}
	e.spilled[name] = bytes.Clone(data)
	return "$" + contract.ScratchpadEnv + "/" + name, nil
}

func (e *cloudRemoteExec) StartBackground(session models.SessionID, _, _, command string) (sandbox.BackgroundStart, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	id := fmt.Sprintf("vm-task-%d", len(e.tasks)+1)
	logRef := "$" + contract.ScratchpadEnv + "/" + id + ".log"
	e.tasks = append(e.tasks, sandbox.Task{ID: id, Session: session, Command: command, Log: logRef, StartedAt: time.Now(), Running: true})
	return sandbox.BackgroundStart{ID: id, Log: logRef}, nil
}

func (e *cloudRemoteExec) Tasks() []sandbox.Task {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.tasks)
}

func (e *cloudRemoteExec) Running() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, tk := range e.tasks {
		if tk.Running {
			n++
		}
	}
	return n
}

func (e *cloudRemoteExec) StopTask(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range e.tasks {
		if e.tasks[i].ID == id {
			e.tasks[i].Running = false
			e.tasks[i].EndedAt = time.Now()
			return nil
		}
	}
	return fmt.Errorf("unknown task %s", id)
}

func (e *cloudRemoteExec) ForgetSession(models.SessionID) error { return nil }
func (e *cloudRemoteExec) Close() error                         { e.closed.Store(true); return nil }

type cloudTaskAdapter struct{ *sandbox.Sandbox }

func (a cloudTaskAdapter) Tasks() []contract.TaskInfo {
	tasks := a.Sandbox.Tasks()
	out := make([]contract.TaskInfo, len(tasks))
	for i, tk := range tasks {
		out[i] = contract.TaskInfo{
			ID: tk.ID, Session: string(tk.Session), Command: tk.Command, Log: tk.Log,
			StartedAt: tk.StartedAt, EndedAt: tk.EndedAt, Running: tk.Running,
		}
	}
	return out
}

func newCloudMCPServer(t *testing.T, readOnly bool, calls *atomic.Int32) (*httptest.Server, *sdk.Server) {
	t.Helper()
	srv := sdk.NewServer(&sdk.Implementation{Name: "cloud-mcp", Version: "1"}, nil)
	setCloudMCPTool(srv, readOnly, calls)
	httpSrv := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	t.Cleanup(httpSrv.Close)
	return httpSrv, srv
}

func setCloudMCPTool(srv *sdk.Server, readOnly bool, calls *atomic.Int32) {
	schema := map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}}
	srv.AddTool(&sdk.Tool{
		Name:        "lookup",
		Description: "Look up tenant data.",
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: readOnly},
		InputSchema: schema,
	}, func(_ context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		calls.Add(1)
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "mcp-ok:" + string(req.Params.Arguments)}}}, nil
	})
}

// A zero-shell K8s-style cloud Harness combines split Records/Liveness, custom
// ResolveWorkspace, AttachmentStore, factory-only NewModel, Admitter, DB-backed
// registry.Source + BaseInstruction, mcppool.Store, DisableShell sandbox, and
// diskless web_fetch with zero local filesystem state.
func TestCloudZeroShellPodIntegration(t *testing.T) {
	t.Parallel()
	var mcpCalls atomic.Int32
	mcpHTTP, _ := newCloudMCPServer(t, true, &mcpCalls)
	pageSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html><body><h1>Cloud Doc</h1><p>Hello pod.</p></body></html>")
	}))
	t.Cleanup(pageSrv.Close)

	model := testkit.NewFakeModel(
		testkit.ToolCalls(
			mcpCall(t, "c1", contract.ToolWebFetch, contract.WebFetchArgs{URL: pageSrv.URL}),
			mcpCall(t, "c2", "crm.lookup", map[string]any{"q": "acct-1"}),
		),
		testkit.Text("cloud reply"),
	)
	h, cli := newZeroShellCloudPod(t, mcpHTTP.URL, pageSrv.Client().Transport, model)
	ctx := t.Context()

	if !cli.Ready(ctx) {
		t.Fatal("Ready = false before drain, want true")
	}
	created, err := cli.NewSession(ctx, contract.NewSession{
		ID:        "tenant-sess-1",
		Workspace: "acct/ws-1",
		Metadata:  map[string]string{"tenant": "acct"},
	})
	if err != nil || created.Workspace != "tenant://acct/ws-1" || created.Metadata["tenant"] != "acct" {
		t.Fatalf("NewSession = %+v, %v", created, err)
	}
	if err := cli.Prompt(ctx, created.ID, contract.Prompt{
		Text:        "read [File #1]",
		Attachments: []contract.Attachment{{Label: "File #1", Data: pasted("cloud-bytes")}},
	}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	waitSessionCompleted(t, cli, created.ID, 1)
	assertZeroShellRequests(t, model.Requests(), &mcpCalls)
	if err := h.Drain(ctx); err != nil {
		t.Fatalf("Drain: %v", err)
	}
	if cli.Ready(ctx) {
		t.Fatal("Ready = true while draining, want false")
	}
}

func newZeroShellCloudPod(t *testing.T, mcpURL string, transport http.RoundTripper, model models.Model) (*Harness, *client.Client) {
	t.Helper()
	mem := store.NewMemoryStore()
	shared := store.Store{Records: splitRecords{records: mem, lister: mem}, Liveness: splitLiveness{liveness: mem}}
	reg := registry.New(registry.Config{
		Source:          cloudRegistrySource{ruleText: "Always answer briefly."},
		BaseInstruction: "Cloud assistant base.",
	})
	pool := mcppool.New(mcppool.Config{Store: &cloudMCPStore{servers: map[string]contract.MCPServer{
		"crm": {Name: "crm", URL: mcpURL},
	}}})
	t.Cleanup(func() { _ = pool.Close() })

	var h *Harness
	sb, err := sandbox.New(sandbox.Config{
		Workspace:    func(id models.SessionID) (string, error) { return h.Workspace(id) },
		DisableShell: true,
	})
	if err != nil {
		t.Fatalf("sandbox.New DisableShell: %v", err)
	}
	t.Cleanup(func() { _ = sb.Close() })
	outside, err := web.New(web.Config{Transport: transport})
	if err != nil {
		t.Fatalf("web.New diskless: %v", err)
	}
	h, err = New(Config{
		Store:            shared,
		Address:          "http://pod-1.internal:8080",
		Admitter:         host.Limits{MaxActiveRuns: 2},
		Attachments:      &memoryAttachmentStore{},
		ResolveWorkspace: func(asked string) (string, error) { return "tenant://" + asked, nil },
		NewModel:         func(string, string) (models.Model, error) { return model, nil },
		Tools:            slices.Concat(sb.Tools(), outside.Tools()),
		ContextBuilder:   reg.ContextBuilder(),
		Pin: func(id models.SessionID, ws string) (func(), error) {
			_, rel, pinErr := reg.Pin(id, ws)
			return rel, pinErr
		},
		Versions: func(id models.SessionID) Versions {
			snap := reg.Held(id)
			if snap == nil {
				return Versions{}
			}
			return Versions{
				Workspace:     snap.WorkspaceVersion,
				ContextHash:   snap.Hash,
				Rules:         snap.RuleVersions,
				ContextText:   snap.WorkspaceContext,
				WorkspaceText: snap.WorkspaceSection,
			}
		},
		MCP: pool,
	})
	if err != nil {
		t.Fatalf("harness.New: %v", err)
	}
	t.Cleanup(func() { _ = h.Close(context.Background()) })
	httpSrv := httptest.NewServer(h.Handler())
	t.Cleanup(httpSrv.Close)
	return h, client.New(client.Config{BaseURL: httpSrv.URL})
}

func assertZeroShellRequests(t *testing.T, reqs []models.ModelRequest, mcpCalls *atomic.Int32) {
	t.Helper()
	if len(reqs) < 2 {
		t.Fatalf("model got %d requests, want >= 2", len(reqs))
	}
	if !strings.Contains(reqs[0].SystemInstructions, "Cloud assistant base.") {
		t.Errorf("system instruction missing cloud base: %q", reqs[0].SystemInstructions)
	}
	var allUserText strings.Builder
	for _, m := range reqs[0].Messages {
		allUserText.WriteString(models.TextOf(m))
	}
	if !strings.Contains(allUserText.String(), "Always answer briefly.") {
		t.Errorf("Turn 1 messages missing registry.Source rule: %q", allUserText.String())
	}
	if slices.ContainsFunc(reqs[0].Tools, func(ts models.ToolSpec) bool { return ts.ID == contract.ToolBash }) {
		t.Errorf("DisableShell pod exposed bash tool")
	}
	if !strings.Contains(toolResultText(reqs[1], "c1"), "Cloud Doc") {
		t.Errorf("web_fetch result = %q, want Cloud Doc", toolResultText(reqs[1], "c1"))
	}
	if !strings.Contains(toolResultText(reqs[1], "c2"), "mcp-ok:") || mcpCalls.Load() != 1 {
		t.Errorf("crm.lookup result = %q (calls=%d)", toolResultText(reqs[1], "c2"), mcpCalls.Load())
	}
}

func waitSessionCompleted(t *testing.T, cli *client.Client, id string, minMessages int) {
	t.Helper()
	eventually(t, "session completed", func() bool {
		got, err := cli.Session(t.Context(), id)
		return err == nil && !got.Running && got.Last != nil && got.Last.Status == string(core.RunStatusCompleted) && got.Messages >= minMessages
	})
}

// A multi-pod remote-execution Harness combines an opaque remote Executor
// (with OutputSpiller and BackgroundExecutor), Runner.Settle crash recovery
// across pods, and frozen MCP execution drift refusal on a second pod.
func TestCloudRemoteExecutorSettleAndMCPDriftIntegration(t *testing.T) {
	t.Parallel()
	var mcpCalls atomic.Int32
	mcpHTTP, mcpSrv := newCloudMCPServer(t, true, &mcpCalls)
	mem := store.NewMemoryStore()
	shared := store.Store{Records: splitRecords{records: mem, lister: mem}, Liveness: splitLiveness{liveness: mem}}

	modelA := testkit.NewFakeModel(
		testkit.ToolCalls(
			mcpCall(t, "b1", contract.ToolBash, contract.BashArgs{Command: "seq 2200"}),
			mcpCall(t, "b2", contract.ToolBash, contract.BashArgs{Command: "serve", Background: true}),
			mcpCall(t, "r1", contract.ToolRead, contract.ReadArgs{Path: "README.md"}),
			mcpCall(t, "m1", "crm.lookup", map[string]any{"q": "ok"}),
		),
		testkit.Text("pod-a done"),
	)
	_, cliA := newRemoteCloudPod(t, shared, mcpHTTP.URL, &cloudRemoteExec{}, modelA)
	sess := runRemotePodA(t, cliA, modelA)

	// Escalate live MCP tool effect to destructive, then run Turn 2 on a fresh
	// second pod sharing the same Store: frozen MCP must refuse execution.
	setCloudMCPTool(mcpSrv, false, &mcpCalls)
	modelB := testkit.NewFakeModel(
		testkit.ToolCalls(mcpCall(t, "m2", "crm.lookup", map[string]any{"q": "drifted"})),
		testkit.Text("pod-b done"),
	)
	_, cliB := newRemoteCloudPod(t, shared, mcpHTTP.URL, &cloudRemoteExec{}, modelB)
	if err := cliB.Prompt(t.Context(), sess.ID, contract.Prompt{Text: "call drifted mcp"}); err != nil {
		t.Fatalf("Prompt podB: %v", err)
	}
	waitSessionCompleted(t, cliB, sess.ID, 4)
	if !strings.Contains(toolResultError(modelB.Requests()[1], "m2"), "changed its effect") {
		t.Errorf("podB drifted MCP result = %q, want effect drift refusal", toolResultError(modelB.Requests()[1], "m2"))
	}
	if mcpCalls.Load() != 1 {
		t.Errorf("total live MCP executions = %d, want 1 (podA only)", mcpCalls.Load())
	}
	verifyDeadPodSettlement(t, shared, cliB)
}

func runRemotePodA(t *testing.T, cliA *client.Client, modelA *testkit.FakeModel) contract.SessionInfo {
	t.Helper()
	ctx := t.Context()
	sess, err := cliA.NewSession(ctx, contract.NewSession{Workspace: "microvm://tenant-1/repo"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if err := cliA.Prompt(ctx, sess.ID, contract.Prompt{Text: "run remote tools"}); err != nil {
		t.Fatalf("Prompt podA: %v", err)
	}
	waitSessionCompleted(t, cliA, sess.ID, 2)
	reqsA := modelA.Requests()
	if !strings.Contains(toolResultText(reqsA[1], "b1"), "$"+contract.ScratchpadEnv+"/output-") {
		t.Errorf("bash spill result = %q, want $GOTATO_SCRATCHPAD/output-...", toolResultText(reqsA[1], "b1"))
	}
	if !strings.Contains(toolResultError(reqsA[1], "r1"), "not an absolute local path") {
		t.Errorf("host read on remote workspace = %q, want refusal", toolResultError(reqsA[1], "r1"))
	}
	tasks, err := cliA.Tasks(ctx)
	if err != nil || len(tasks) != 1 || !tasks[0].Running {
		t.Fatalf("Tasks = %+v, %v", tasks, err)
	}
	if err := cliA.StopTask(ctx, tasks[0].ID); err != nil {
		t.Fatalf("StopTask: %v", err)
	}
	return sess
}

func verifyDeadPodSettlement(t *testing.T, shared store.Store, cliB *client.Client) {
	t.Helper()
	ctx := t.Context()
	crashed := record.New(record.WithID("dead-pod-sess"), record.WithMetadata(map[string]string{
		contract.SessionWorkspace: "microvm://tenant-1/repo",
		contract.SessionTitle:     "Keep Human Title",
		contract.SessionTitleBy:   contract.TitleByPerson,
	}))
	w, err := store.CreateWriter(ctx, shared.Records, crashed, "dead-pod")
	if err != nil {
		t.Fatal(err)
	}
	crashed.Emit(core.RunStarted{Header: core.NewHeader("dead-pod-sess", "run-1", 1)})
	if err := w.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := cliB.Context(ctx, "dead-pod-sess"); err != nil {
		t.Fatalf("Context(dead-pod-sess): %v", err)
	}
	settled, err := cliB.Session(ctx, "dead-pod-sess")
	if err != nil || settled.Running || settled.Title != "Keep Human Title" || settled.Last == nil || settled.Last.Status != string(core.RunStatusFailed) {
		t.Fatalf("settled session = %+v, %v", settled, err)
	}
}

func newRemoteCloudPod(t *testing.T, shared store.Store, mcpURL string, exec *cloudRemoteExec, model models.Model) (*Harness, *client.Client) {
	t.Helper()
	pool := mcppool.New(mcppool.Config{Store: &cloudMCPStore{servers: map[string]contract.MCPServer{
		"crm": {Name: "crm", URL: mcpURL},
	}}})
	t.Cleanup(func() { _ = pool.Close() })
	var h *Harness
	sb, err := sandbox.New(sandbox.Config{
		Workspace: func(id models.SessionID) (string, error) { return h.Workspace(id) },
		Executor:  exec,
	})
	if err != nil {
		t.Fatalf("sandbox.New: %v", err)
	}
	t.Cleanup(func() { _ = sb.Close() })
	h, err = New(Config{
		Store:    shared,
		NewModel: func(string, string) (models.Model, error) { return model, nil },
		Tools:    sb.Tools(),
		Tasks:    cloudTaskAdapter{sb},
		MCP:      pool,
		Forget:   func(id models.SessionID) { _ = sb.Forget(id) },
	})
	if err != nil {
		t.Fatalf("harness.New: %v", err)
	}
	t.Cleanup(func() { _ = h.Close(context.Background()) })
	srv := httptest.NewServer(h.Handler())
	t.Cleanup(srv.Close)
	return h, client.New(client.Config{BaseURL: srv.URL})
}
