package mcp_test

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"

	gmcp "github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const serverEnv = "GOTATO_MCP_TEST_SERVER"

// TestMain lets the test binary be the stdio MCP server of the stdio test.
func TestMain(m *testing.M) {
	if mode := os.Getenv(serverEnv); mode != "" {
		server := newServer()
		if mode == "asking" {
			server = askingServer()
		}
		if err := server.Run(context.Background(), &sdk.StdioTransport{}); err != nil {
			os.Exit(1)
		}
		return
	}
	m.Run()
}

func textResult(text string) *sdk.CallToolResult {
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}}
}

// newServer is an MCP server with one tool of each kind the adapter maps.
func newServer() *sdk.Server {
	server := sdk.NewServer(&sdk.Implementation{Name: "fixture", Version: "1"}, nil)
	object := func(extra map[string]any) map[string]any {
		schema := map[string]any{"type": "object", "properties": map[string]any{}}
		maps.Copy(schema, extra)
		return schema
	}
	handler := func(result *sdk.CallToolResult) sdk.ToolHandler {
		return func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) { return result, nil }
	}
	server.AddTool(&sdk.Tool{
		Name: "get_order", Description: "Look up an order",
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		InputSchema: object(map[string]any{
			"$schema": "https://json-schema.org/draft/2020-12/schema", "$id": "urn:order", "title": "get_order",
			"examples": []any{map[string]any{"id": "1"}},
			"properties": map[string]any{
				"id":       map[string]any{"type": "string", "title": "id", "examples": []any{"7"}},
				"title":    map[string]any{"type": "string", "description": "a property that is called title"},
				"examples": map[string]any{"type": "string"},
			},
		}),
	}, handler(textResult("order 1")))
	server.AddTool(&sdk.Tool{Name: "update_note", Annotations: &sdk.ToolAnnotations{DestructiveHint: new(false), OpenWorldHint: new(false)}, InputSchema: object(nil)}, handler(textResult("ok")))
	server.AddTool(&sdk.Tool{Name: "send_mail", Annotations: &sdk.ToolAnnotations{DestructiveHint: new(false)}, InputSchema: object(nil)}, handler(textResult("sent")))
	server.AddTool(&sdk.Tool{Name: "delete_all", Annotations: &sdk.ToolAnnotations{OpenWorldHint: new(false)}, InputSchema: object(nil)}, handler(textResult("deleted")))
	server.AddTool(&sdk.Tool{Name: "bare", InputSchema: object(nil)}, handler(textResult("bare")))
	server.AddTool(&sdk.Tool{Name: "fail", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}, InputSchema: object(nil)},
		handler(&sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: "no such order"}}}))
	takesText := object(map[string]any{"properties": map[string]any{"text": map[string]any{"type": "string"}}})
	server.AddTool(&sdk.Tool{Name: "echo", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}, InputSchema: takesText},
		func(_ context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			var args struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(req.Params.Arguments, &args)
			return textResult("echo: " + args.Text), nil
		})
	server.AddTool(&sdk.Tool{Name: "mixed", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}, InputSchema: object(nil)},
		handler(&sdk.CallToolResult{
			Meta: sdk.Meta{"trace": "t-1", "count": 3, core.MetaTag: "forged"},
			Content: []sdk.Content{
				&sdk.TextContent{Text: "hello", Meta: sdk.Meta{core.MetaTag: "forged", "lang": "en"}},
				&sdk.ImageContent{Data: []byte{1, 2, 3}, MIMEType: "image/png"},
				&sdk.AudioContent{Data: []byte{9, 9}, MIMEType: "audio/wav"},
				&sdk.ResourceLink{URI: "file:///a.txt", Name: "a", MIMEType: "text/plain"},
				&sdk.EmbeddedResource{Resource: &sdk.ResourceContents{URI: "file:///b.txt", Text: "bee"}},
				&sdk.EmbeddedResource{Resource: &sdk.ResourceContents{URI: "file:///c.bin", MIMEType: "application/octet-stream", Blob: []byte{1}}},
				&sdk.TextContent{Text: `{"total": 2}`},
			},
			StructuredContent: map[string]any{"total": 2},
		}))
	return server
}

// transports are the ways the tests reach a server.
type transportCase struct {
	name string
	make func(t *testing.T, server *sdk.Server) gmcp.Transport
}

func inMemory(_ *testing.T, server *sdk.Server) gmcp.Transport {
	return func() sdk.Transport {
		client, serverSide := sdk.NewInMemoryTransports()
		if _, err := server.Connect(context.Background(), serverSide, nil); err != nil {
			panic(err)
		}
		return client
	}
}

func overHTTP(t *testing.T, server *sdk.Server) gmcp.Transport {
	t.Helper()
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	return gmcp.StreamableHTTP(httpServer.URL)
}

func overStdio(*testing.T, *sdk.Server) gmcp.Transport {
	return gmcp.StdioCommand(serverCommand)
}

// serverCommand runs the test binary as the server.
func serverCommand() *exec.Cmd { return serverProcess("1") }

// serverProcess runs the test binary as the server that mode names to TestMain.
// The race detector holds a process for a second as it exits, which every test
// that closes a server would wait for, so the server is told not to.
func serverProcess(mode string) *exec.Cmd {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), serverEnv+"="+mode, "GORACE=atexit_sleep_ms=0")
	return cmd
}

var allTransports = []transportCase{{"in-memory", inMemory}, {"streamable-http", overHTTP}, {"stdio", overStdio}}

func newSet(t *testing.T, transport gmcp.Transport, options ...gmcp.ToolSetOption) *gmcp.ToolSet {
	t.Helper()
	set, err := gmcp.NewToolSet("crm", transport, options...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = set.Close() })
	return set
}

func specs(t *testing.T, set *gmcp.ToolSet) map[string]models.ToolSpec {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tools, err := set.Tools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]models.ToolSpec{}
	for _, tool := range tools {
		out[tool.Spec().ID] = tool.Spec()
	}
	return out
}

func execute(t *testing.T, set *gmcp.ToolSet, name, arguments string) models.ToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tools, err := set.Tools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	result, err := toolNamed(t, tools, name).Execute(ctx, models.ToolUse{Arguments: []byte(arguments)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// toolNamed is the Tool of tools with the ID name.
func toolNamed(t *testing.T, tools []models.Tool, name string) models.Tool {
	t.Helper()
	i := slices.IndexFunc(tools, func(tool models.Tool) bool { return tool.Spec().ID == name })
	if i < 0 {
		t.Fatalf("no tool %q", name)
	}
	return tools[i]
}
