package harness

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"encoding/json"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/mcppool"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// A prompt that is refused reads no MCP server's definition and holds none.
func TestARefusedPromptReadsNoMCPServer(t *testing.T) {
	t.Parallel()
	store := &alternatingMCPStore{defs: []contract.MCPServer{{Name: "fix", URL: oneToolServer(t, "fix")}}}
	pool := mcppool.New(mcppool.Config{Store: store})
	t.Cleanup(func() { _ = pool.Close() })
	model, release := blocked(testkit.Text("one"))
	defer release()
	r := newRig(t, model, func(c *testConfig) { c.MCP = pool })
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	eventually(t, "the model call", func() bool { return len(model.Requests()) == 1 })
	read := store.count()
	for what, p := range map[string]contract.Prompt{"blank": {Text: " "}, "busy": {Text: "second"}} {
		if status, _ := r.prompt(s.ID, p); status == http.StatusAccepted {
			t.Fatalf("the %s prompt was accepted", what)
		}
	}
	if got := store.count(); got != read {
		t.Errorf("refused prompts read the MCP servers %d times, want none", got-read)
	}
}

// Whatever state the file is in, a Run completes, and it has the tools of the
// servers that are right and on, and of no other.
func TestEveryStateOfTheMCPFileCompletesARun(t *testing.T) {
	t.Parallel()
	echo := newMCPEcho(t)
	on, off := `{"url":"`+echo.url+`"}`, `{"url":"`+echo.url+`","disabled":true}`
	for _, tc := range []struct {
		name, file string
		want       []string
	}{
		{name: "absent"},
		{name: "blank", file: " "},
		{name: "no servers", file: `{"mcpServers":{}}`},
		{name: "all disabled", file: `{"mcpServers":{"a":` + off + `,"b":` + off + `}}`},
		{name: "does not parse", file: `{"mcpServers":`},
		{name: "partly right", file: `{"mcpServers":{"a":` + on + `,"b":` + off + `,"c":{"command":1}}}`, want: []string{"a.echo"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			model := testkit.NewFakeModel(testkit.Text("done"))
			r, global := mcpRig(t, nil, withModel(model))
			file := filepath.Join(global, contract.MCPFile)
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if tc.file != "" {
				if err := os.WriteFile(file, []byte(tc.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			s := r.create(t.TempDir())
			r.completes(s.ID, contract.Prompt{Text: "hi"}, 1)
			request, _ := model.LastRequest()
			if got := serverTools(request); !slices.Equal(got, tc.want) {
				t.Errorf("the model was given the tools %q of MCP servers, want %q", got, tc.want)
			}
		})
	}
}

// A prompt refused while the first Turn still lists a slow server takes no tool
// from the Run that goes.
func TestARefusedPromptDuringAListingDropsNoTool(t *testing.T) {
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

	if sent, _ := model.LastRequest(); !slices.Equal(serverTools(sent), []string{"fix.lookup"}) {
		t.Fatalf("the first Turn tells of the tools %q, want the listed one", serverTools(sent))
	}
}

// A first Run that is stopped while a server still starts sent nothing and kept
// nothing: the next Run tells of the server, on this Daemon and on another.
func TestAStopDuringTheFirstListingKeepsNothing(t *testing.T) {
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
			if sent, _ := model.LastRequest(); !slices.Equal(serverTools(sent), []string{"fix.lookup"}) {
				t.Errorf("the model was told of the tools %q, want the server's", serverTools(sent))
			}
		})
	}
}
