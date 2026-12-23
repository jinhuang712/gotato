package mcppool_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/cmd/mcp"
	"github.com/jinhuang712/gotato/harness/cmd/mcp/mcppool"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// waitForNotice bounds the wait for a notice of a Daemon.
const waitForNotice = 20 * time.Second

// A Daemon tells its Clients when a Run connects a server, and again when that
// server stopped after no Run held it for the grace period. A tool that a Run
// called is called again by the next one, which starts the server anew.
func TestADaemonTellsOfTheServerARunStarted(t *testing.T) {
	upstream := sdk.NewServer(&sdk.Implementation{Name: "echo", Version: "1"}, nil)
	upstream.AddTool(&sdk.Tool{Name: "echo", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "echoed"}}}, nil
		})
	server := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return upstream }, nil))
	t.Cleanup(server.Close)

	global := t.TempDir()
	for name, text := range map[string]string{
		contract.KeyFile:    "ANTHROPIC_API_KEY=test-key\n",
		contract.ModelsFile: `{"default": {"model": "anthropic/claude-haiku-5-5"}}`,
		contract.MCPFile:    `{"mcpServers": {"fix": {"url": "` + server.URL + `"}}}`,
	} {
		if err := os.WriteFile(filepath.Join(global, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The model holds the Run, and with it the server, until gate closes.
	gate, model := make(chan struct{}), testkit.NewFakeModel(callEcho("one"), testkit.Text("done"), callEcho("two"), testkit.Text("done"))
	model.Block = gate
	l, err := local.New(local.Config{
		DataDir: t.TempDir(), GlobalDir: global, Version: "test",
		NewModel:     func(string, string) (models.Model, error) { return model, nil },
		ToolProvider: mcp.New(mcppool.WithGrace(mcppool.Config{Dir: global}, 50*time.Millisecond)),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	daemon := httptest.NewServer(l.Handler())
	ctx, cancel := context.WithTimeout(t.Context(), waitForNotice)
	t.Cleanup(func() {
		cancel()
		daemon.CloseClientConnections()
		daemon.Close()
		closing, done := context.WithTimeout(context.Background(), waitForNotice)
		defer done()
		if err := l.Close(closing); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	c := client.New(client.Config{BaseURL: daemon.URL})
	session, err := c.NewSession(ctx, contract.NewSession{Workspace: t.TempDir()})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	notices, err := c.Notices(ctx)
	if err != nil {
		t.Fatalf("Notices: %v", err)
	}
	defer func() { _ = notices.Close() }()
	// expect waits for the next notice of the servers and reads the list, as a Client does.
	expect := func(want contract.MCPState) {
		t.Helper()
		for {
			notice, err := notices.Next(ctx)
			if err != nil {
				t.Fatalf("no notice that the server is %s: %v", want, err)
			}
			if notice.Kind == contract.NoticeMCPServers {
				break
			}
		}
		list, err := c.MCPServers(ctx)
		if err != nil || len(list.Servers) != 1 || list.Servers[0].State != want {
			t.Fatalf("the servers after the notice = %+v, %v; want the one %s", list.Servers, err, want)
		}
	}
	if err := c.Prompt(ctx, session.ID, contract.Prompt{Text: "hi"}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	expect(contract.MCPStateConnected)
	close(gate)
	expect(contract.MCPStateIdle)
	if err := c.Prompt(ctx, session.ID, contract.Prompt{Text: "again"}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	expect(contract.MCPStateConnected)
	expect(contract.MCPStateIdle)
	requests := model.Requests()
	if len(requests) != 4 {
		t.Fatalf("the model was asked %d times, want 4", len(requests))
	}
	for i, id := range []models.ToolCallID{"one", "two"} {
		last := requests[2*i+1].Messages
		if got := last[len(last)-1]; got.ToolResult == nil || got.ToolResult.CallID != id || models.TextOf(got) != "echoed" {
			t.Errorf("the model read %+v of the call %s, want the tool's result", got, id)
		}
	}
}

// callEcho is a reply that calls the tool echo of the server fix.
func callEcho(id models.ToolCallID) testkit.Script {
	return testkit.ToolCalls(models.ToolCall{ID: id, ToolID: "call", Arguments: []byte(`{"name": "fix.echo", "parameters": {}}`)})
}
