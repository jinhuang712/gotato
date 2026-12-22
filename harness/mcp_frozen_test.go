package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// mcpToolsOf names every tool a request holds because of MCP servers: the two
// fixed ones and the servers' own.
func mcpToolsOf(request models.ModelRequest) []string {
	var out []string
	for _, id := range []string{contract.ToolMCPSearch, contract.ToolCallTool} {
		if hasTool(request.Tools, id) {
			out = append(out, id)
		}
	}
	return append(out, serverTools(request)...)
}

// A Session with no MCP server is sent what a Harness that knows none sends,
// byte for byte, and keeps no more than that it began so.
func TestASessionWithNoServerPaysNothingForMCP(t *testing.T) {
	t.Parallel()
	request := func(edit func(*testConfig)) (models.ModelRequest, map[string]string) {
		model := testkit.NewFakeModel(testkit.Text("done"))
		r := newRig(t, model, func(c *testConfig) {
			withModel(model)(c)
			edit(c)
		})
		s := r.create("")
		r.completes(s.ID, contract.Prompt{Text: "hi"}, 1)
		sent, _ := model.LastRequest()
		return sent, r.metadata(s.ID)
	}
	without, _ := request(func(*testConfig) {})
	pool, _ := newMCPPool(t, map[string]any{"off": map[string]any{"command": "x", "disabled": true}})
	with, metadata := request(func(c *testConfig) { c.MCP = pool })
	if !bytes.Equal(marshalTools(t, with.Tools), marshalTools(t, without.Tools)) || with.SystemInstructions != without.SystemInstructions {
		t.Errorf("a Session with no MCP server is sent the tools %q of them", mcpToolsOf(with))
	}
	if stored := metadata[contract.SessionMCPTools]; stored != noMCPServers {
		t.Errorf("a Session with no MCP server keeps %q about them, want %q", stored, noMCPServers)
	}
}

// The first server added to a Session changes no byte before its messages: the
// model is told of the server and that it is out of reach until a compaction,
// and a new Session has its tools at once.
func TestTheFirstServerWaitsForACompactionOrANewSession(t *testing.T) {
	t.Parallel()
	echo := newMCPEcho(t)
	model := testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two"), testkit.Text("three"), testkit.Text("fresh"))
	r, global := mcpRig(t, map[string]any{}, withModel(model))
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	writeMCPServers(t, global, map[string]any{"fix": map[string]any{"url": echo.url}})
	r.completes(s.ID, contract.Prompt{Text: "second"}, 2)
	r.completes(s.ID, contract.Prompt{Text: "third"}, 3)
	fresh := r.create(t.TempDir())
	r.completes(fresh.ID, contract.Prompt{Text: "fresh"}, 1)

	requests := model.Requests()
	for i, sent := range requests[1:3] {
		if !bytes.Equal(marshalTools(t, sent.Tools), marshalTools(t, requests[0].Tools)) || sent.SystemInstructions != requests[0].SystemInstructions {
			t.Errorf("request %d changed the tools or the instruction of the Session", i+2)
		}
	}
	if !hasNoticeText(requests[1], postoffice.NoticeMCPChanged, "until it is compacted") || hasNoticeText(requests[1], postoffice.NoticeMCPChanged, contract.ToolCallTool) {
		t.Error("the model was not told that the server is out of reach here, or was told of a tool it does not have")
	}
	if want := []string{contract.ToolMCPSearch, contract.ToolCallTool, "fix.echo"}; !slices.Equal(mcpToolsOf(requests[3]), want) {
		t.Errorf("a new Session has the tools %q of MCP servers, want %q", mcpToolsOf(requests[3]), want)
	}
	if got := echo.sessions(); got != 1 {
		t.Errorf("the server was opened %d times, want once, for the new Session", got)
	}
}

// Looking at a Session before its first message fixes nothing: a server added
// after that is there from the first Turn.
func TestLookingAtASessionFreezesNoTools(t *testing.T) {
	t.Parallel()
	echo := newMCPEcho(t)
	model := testkit.NewFakeModel(testkit.Text("done"))
	r, global := mcpRig(t, map[string]any{}, withModel(model))
	s := r.create(t.TempDir())
	if status := r.do(http.MethodGet, path(contract.RuntimeRouteContext, s.ID), nil, nil); status != http.StatusOK {
		t.Fatalf("context = %d", status)
	}
	writeMCPServers(t, global, map[string]any{"fix": map[string]any{"url": echo.url}})
	r.completes(s.ID, contract.Prompt{Text: "hi"}, 1)
	if sent, _ := model.LastRequest(); !hasTool(sent.Tools, "fix.echo") {
		t.Errorf("the first Turn has the tools %q of MCP servers, want the one added", mcpToolsOf(sent))
	}
}

// The tools a Session froze are in its Record before the first request that
// holds them, so a Daemon that takes over after a crash sends the same ones:
// also when the Session went back to its first message and froze the same.
func TestFrozenToolsAreStoredBeforeTheyAreSent(t *testing.T) {
	t.Parallel()
	var r *rig
	var id string
	var stored []string
	model := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) {
		stored = append(stored, r.metadata(id)[contract.SessionMCPTools])
		return testkit.Text("done"), nil
	})
	r, _ = mcpRig(t, map[string]any{"fix": map[string]any{"url": newMCPEcho(t).url}}, withModel(model))
	id = r.create(t.TempDir()).ID
	r.completes(id, contract.Prompt{Text: "first"}, 1)
	r.completes(id, contract.Prompt{Text: "anew", Before: r.messageID(id, "first")}, 2)
	for i, raw := range append(stored, r.metadata(id)[contract.SessionMCPTools]) {
		if !strings.Contains(raw, "fix.echo") {
			t.Errorf("the Record holds %q at read %d, want the tools of the request", raw, i+1)
		}
	}
}

// A compaction between two Runs has the next Run list the servers anew, once:
// on a Daemon that did not see the compaction, and not again on the one that
// did, though the servers changed since.
func TestACompactionBetweenRunsCountsOnce(t *testing.T) {
	t.Parallel()
	first, second := newMCPEcho(t).url, newMCPEcho(t).url
	dir := t.TempDir()
	model := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) { return testkit.Text("done"), nil })
	on := func(c *testConfig) {
		withModel(model)(c)
		c.DataDir = dir
	}
	here, global := mcpRig(t, map[string]any{}, on)
	s := here.create(t.TempDir())
	here.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	here.completes(s.ID, contract.Prompt{Text: "second"}, 2)
	var compacted struct{ Replaced bool }
	if status := here.do(http.MethodPost, path(contract.RuntimeRouteCompact, s.ID), nil, &compacted); status != http.StatusOK || !compacted.Replaced {
		t.Fatalf("compact = %d, %+v", status, compacted)
	}
	there, _ := mcpRig(t, map[string]any{"one": map[string]any{"url": first}}, on)
	there.completes(s.ID, contract.Prompt{Text: "third"}, 3)
	writeMCPServers(t, global, map[string]any{"two": map[string]any{"url": second}})
	here.completes(s.ID, contract.Prompt{Text: "fourth"}, 4)
	for i, sent := range model.Requests()[len(model.Requests())-2:] {
		if got := serverTools(sent); !slices.Equal(got, []string{"one.echo"}) {
			t.Errorf("Run %d after the compaction has the tools %q, want those of the first", i+1, got)
		}
	}
}

// refusingRecords fails every write that holds the listed tools of a server.
type refusingRecords struct{ splitRecords }

func (s refusingRecords) Append(ctx context.Context, id string, after uint64, entries []record.Entry, h record.Header) error {
	for _, entry := range entries {
		if entry.Kind == core.EventKindMetadataChanged && bytes.Contains(entry.Data, []byte("fix.echo")) {
			return errors.New("the disk is full")
		}
	}
	return s.splitRecords.Append(ctx, id, after, entries, h)
}

// Tools that cannot be stored are not sent: no other Daemon would know them.
func TestToolsThatCannotBeStoredAreNotSent(t *testing.T) {
	t.Parallel()
	echo := newMCPEcho(t).url
	mem := store.NewMemoryStore()
	model := testkit.NewFakeModel(testkit.Text("done"))
	r, _ := mcpRig(t, map[string]any{"fix": map[string]any{"url": echo}}, func(c *testConfig) {
		withModel(model)(c)
		c.DataDir = ""
		c.Store = store.Store{Records: refusingRecords{splitRecords{records: mem, lister: mem}}, Liveness: splitLiveness{liveness: mem}}
	})
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	eventually(t, "the end of the Run", func() bool { return !r.h.isRunning(s.ID) })
	if sent := model.Requests(); len(sent) != 0 {
		t.Errorf("%d requests were sent with the tools %q, which the Record does not hold", len(sent), mcpToolsOf(sent[0]))
	}
}

// A first Run that is stopped while a server still starts sent nothing, so it
// froze nothing: the next Run gives the Session the server, on this Daemon and
// on another.
func TestAStopDuringTheFirstListingFreezesNothing(t *testing.T) {
	t.Parallel()
	for _, elsewhere := range []string{"the same Daemon", "another Daemon"} {
		t.Run(elsewhere, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			tool := &mutableMCPTool{spec: models.ToolSpec{ID: "lookup", Name: "lookup", Effect: models.ToolEffectRead, InputSchema: json.RawMessage(`{"type":"object"}`)}}
			gated := &gatedMCPSet{name: "fix", tool: tool, entered: make(chan struct{}), release: make(chan struct{})}
			pool := &gatedMCPPool{set: &mutableMCPSet{name: "fix", tool: tool}, gated: gated}
			model := testkit.NewFakeModel(testkit.Text("done"))
			on := func(c *testConfig) {
				withModel(model)(c)
				c.DataDir, c.MCP = dir, pool
			}
			r := newRig(t, model, on)
			s := r.create(t.TempDir())
			if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
				t.Fatalf("prompt = %d %s", status, code)
			}
			<-gated.entered
			if status := r.do(http.MethodPost, path(contract.RuntimeRouteAbort, s.ID), nil, nil); status != http.StatusAccepted {
				t.Fatalf("abort = %d", status)
			}
			eventually(t, "the stopped Run", func() bool { return r.runsEnded(s.ID, core.RunStatusCanceled) == 1 })
			eventually(t, "the Session to be idle", func() bool { return !r.session(s.ID).Running })
			close(gated.release)
			if elsewhere == "another Daemon" {
				if err := r.h.Close(t.Context()); err != nil {
					t.Fatal(err)
				}
				r = newRig(t, model, on)
			}
			r.completes(s.ID, contract.Prompt{Text: "again"}, 1)
			if sent, _ := model.LastRequest(); !hasTool(sent.Tools, "fix.lookup") {
				t.Errorf("the Session has the tools %q of MCP servers, want the server's", mcpToolsOf(sent))
			}
		})
	}
}

// A fork from before the first message holds nothing of the conversation it was
// made from, so it lists the servers of now.
func TestAForkOfNothingFreezesAnew(t *testing.T) {
	t.Parallel()
	echo := newMCPEcho(t).url
	model := testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two"))
	r, global := mcpRig(t, map[string]any{}, withModel(model))
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	writeMCPServers(t, global, map[string]any{"fix": map[string]any{"url": echo}})
	r.completes(r.fork(s.ID, "first").ID, contract.Prompt{Text: "again"}, 1)
	if sent, _ := model.LastRequest(); !hasTool(sent.Tools, "fix.echo") {
		t.Errorf("the fork has the tools %q of MCP servers, want the one added", mcpToolsOf(sent))
	}
}

// A sub-agent of a Session with no server has none either, though one was
// added since, so both send the same tools and share a prompt cache.
func TestASubagentHasTheToolsOfItsCaller(t *testing.T) {
	t.Parallel()
	for _, ctxMode := range []string{contract.SpawnContextFresh, contract.SpawnContextFork} {
		t.Run(ctxMode, func(t *testing.T) {
			t.Parallel()
			url := newMCPEcho(t).url
			var addServer func()
			model := testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
				switch {
				case strings.Contains(testkit.UserText(request), "child task"):
					return testkit.Text("child done"), nil
				case len(testkit.ToolResults(request)) > 0:
					return testkit.Text("parent done"), nil
				default:
					addServer()
					return testkit.ToolCalls(models.ToolCall{ID: "s", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "child task", Context: ctxMode})}), nil
				}
			})
			r, global := mcpRig(t, map[string]any{}, withModel(model))
			addServer = func() { writeMCPServers(t, global, map[string]any{"fix": map[string]any{"url": url}}) }
			s := r.create(t.TempDir())
			r.completes(s.ID, contract.Prompt{Text: "delegate"}, 1)
			for i, sent := range model.Requests() {
				if got := mcpToolsOf(sent); len(got) != 0 {
					t.Errorf("request %d has the tools %q of MCP servers, want none", i+1, got)
				}
			}
		})
	}
}
