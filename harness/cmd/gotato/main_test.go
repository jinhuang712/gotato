package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/harness/cli"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/models/catalog"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// model is the model the test asks for.
const model = "anthropic/claude-haiku-5-5"

// reply is a whole Anthropic Messages stream that says "pong".
const reply = `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"model":"claude-haiku-5-5","stop_reason":null,"usage":{"input_tokens":3,"output_tokens":0}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pong"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}

event: message_stop
data: {"type":"message_stop"}

`

// The standalone command gives a --temporary harness the MCP servers of the
// person's file. With the same command built without the extension, the model
// hears of no server.
func TestTheCommandHasTheMCPServersOfThePerson(t *testing.T) {
	server := sdk.NewServer(&sdk.Implementation{Name: "fix", Version: "1"}, nil)
	server.AddTool(&sdk.Tool{Name: "echo", Description: "Echo the text.", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return &sdk.CallToolResult{}, nil
		})
	served := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil))
	t.Cleanup(served.Close)

	for _, tc := range []struct {
		name    string
		command cli.Command
		told    bool
	}{
		{"the standalone command", command(), true},
		{"a command without the extension", cli.Command{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked := person(t, `{"mcpServers": {"fix": {"url": "`+served.URL+`"}}}`)
			var out, notes bytes.Buffer
			if code := tc.command.Execute([]string{"--temporary", "--model", model, "ping"}, strings.NewReader(""), &out, &notes); code != 0 || out.String() != "pong\n" {
				t.Fatalf("exit code %d, printed %q and said %q; want pong", code, &out, &notes)
			}
			if got := strings.Contains(asked(), "fix.echo"); got != tc.told {
				t.Errorf("the model was told of the server's tool = %v, want %v", got, tc.told)
			}
		})
	}
}

// person makes a home directory with this MCP file and a fake provider that
// says pong, and works in an empty folder. asked is all the provider was sent.
func person(t *testing.T, mcpFile string) (asked func() string) {
	t.Helper()
	var mu sync.Mutex
	var bodies strings.Builder
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies.Write(body)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(provider.Close)

	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, p := range catalog.Embedded().Providers {
		for _, name := range p.Env {
			t.Setenv(name, "")
		}
	}
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Chdir(t.TempDir())
	global := local.DirsOf(home).Global
	if err := os.MkdirAll(global, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		contract.MCPFile:    mcpFile,
		contract.ModelsFile: `{"providers": {"anthropic": {"endpoint": "` + provider.URL + `/v1/messages"}}}`,
	} {
		if err := os.WriteFile(filepath.Join(global, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return bodies.String()
	}
}
