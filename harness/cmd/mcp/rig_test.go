package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/cmd/mcp"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// waitFor is how long a test polls for a state before it fails.
	waitFor   = 20 * time.Second
	pollEvery = 5 * time.Millisecond
	// deskModel is the model a desk runs on unless a test replaces it.
	deskModel = "anthropic/claude-haiku-5-5"
)

// newServer is an MCP server with no tool yet.
func newServer(name string) *sdk.Server {
	return sdk.NewServer(&sdk.Implementation{Name: name, Version: "1"}, nil)
}

// addTool gives server a tool that answers with what run makes of the text it
// is called with. A tool of that name that was there is replaced.
func addTool(server *sdk.Server, name, description string, reads bool, run func(text string) string) {
	schema := map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}}
	server.AddTool(&sdk.Tool{Name: name, Description: description, Annotations: &sdk.ToolAnnotations{ReadOnlyHint: reads}, InputSchema: schema},
		func(_ context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			var args struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(req.Params.Arguments, &args)
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: run(args.Text)}}}, nil
		})
}

// serve serves server over HTTP until the test ends, and returns its URL.
func serve(t *testing.T, server *sdk.Server) string {
	t.Helper()
	served := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil))
	t.Cleanup(served.Close)
	return served.URL
}

// echoServer is an MCP server over HTTP with one tool, echo, that answers with
// the text it is given.
type echoServer struct {
	url string
	// opened counts the connections made to it, and closed is closed once one
	// is ended.
	opened atomic.Int32
	closed chan struct{}
}

func serveEcho(t *testing.T) *echoServer {
	t.Helper()
	server := newServer("echo")
	addTool(server, "echo", "Echo the text.", true, func(text string) string { return "echo: " + text })
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	e := &echoServer{closed: make(chan struct{})}
	end := sync.OnceFunc(func() { close(e.closed) })
	served := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		if bytes.Contains(body, []byte(`"method":"initialize"`)) {
			e.opened.Add(1)
		}
		handler.ServeHTTP(w, r)
		if r.Method == http.MethodDelete {
			end()
		}
	}))
	t.Cleanup(served.Close)
	e.url = served.URL
	return e
}

// vaultWord is what only the tool of the vault knows.
const vaultWord = "PERIWINKLE-4821"

// serveVault serves an MCP server with one tool, word, and returns its URL.
func serveVault(t *testing.T) string {
	t.Helper()
	server := newServer("vault")
	addTool(server, "word", "Read today's word of the vault.", true, func(string) string { return "Today's word is " + vaultWord + "." })
	return serve(t, server)
}

// at is the entry of a server reached at url.
func at(url string) map[string]any { return map[string]any{"url": url} }

// write writes a file of a test.
func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeServers writes the person's MCP file in dir with these servers.
func writeServers(t *testing.T, dir string, servers map[string]any) {
	t.Helper()
	write(t, filepath.Join(dir, contract.MCPFile), asJSON(t, map[string]any{"mcpServers": servers}))
}

// asJSON is v as JSON, to write it, compare it and show it.
func asJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// desk is a local harness with the MCP extension behind an HTTP server, as a
// Daemon serves it, and a Client of it.
type desk struct {
	t      *testing.T
	local  *local.Local
	client *client.Client
	// global is the person's configuration directory, and workspace the folder
	// its Sessions work in.
	global, workspace string
	close             func()
}

// newDesk opens a desk on model whose person has these servers. Nil servers
// leave the person without the file.
func newDesk(t *testing.T, model models.Model, servers map[string]any) *desk {
	t.Helper()
	cfg := deskConfig(t, model)
	if servers != nil {
		writeServers(t, cfg.GlobalDir, servers)
	}
	return openDesk(t, cfg)
}

// deskConfig is the configuration of a desk on model with the MCP extension.
func deskConfig(t *testing.T, model models.Model) local.Config {
	t.Helper()
	global := t.TempDir()
	write(t, filepath.Join(global, contract.KeyFile), "ANTHROPIC_API_KEY=test-key\n")
	write(t, filepath.Join(global, contract.ModelsFile), `{"default": {"model": "`+deskModel+`"}}`)
	return local.Config{
		DataDir: t.TempDir(), GlobalDir: global, Version: "test",
		NewModel:     func(string, string) (models.Model, error) { return model, nil },
		ToolProvider: mcp.NewToolProvider(global),
	}
}

// openDesk serves the harness of cfg until the test ends or close is called.
func openDesk(t *testing.T, cfg local.Config) *desk {
	t.Helper()
	l, err := local.New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	server := httptest.NewServer(l.Handler())
	d := &desk{t: t, local: l, client: client.New(client.Config{BaseURL: server.URL}), global: cfg.GlobalDir, workspace: t.TempDir()}
	d.close = sync.OnceFunc(func() {
		server.CloseClientConnections()
		server.Close()
		ctx, cancel := context.WithTimeout(context.Background(), waitFor)
		defer cancel()
		if err := l.Close(ctx); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	t.Cleanup(d.close)
	return d
}

// session begins a Session and returns its ID.
func (d *desk) session() string {
	d.t.Helper()
	got, err := d.client.NewSession(d.t.Context(), contract.NewSession{Workspace: d.workspace})
	if err != nil {
		d.t.Fatalf("NewSession: %v", err)
	}
	return got.ID
}

// prompt starts a Run of a Session.
func (d *desk) prompt(session, text string) {
	d.t.Helper()
	if err := d.client.Prompt(d.t.Context(), session, contract.Prompt{Text: text}); err != nil {
		d.t.Fatalf("Prompt %q: %v", text, err)
	}
}

// run starts a Run of a Session and waits until it completed and holds nothing.
func (d *desk) run(session, text string) {
	d.t.Helper()
	d.prompt(session, text)
	completed(d.t, d.client, session, waitFor)
	eventually(d.t, "the Run to let go", func() bool { return d.local.Leases().Runs == 0 })
}

// completed waits until no Run of a Session goes and the last one completed.
func completed(t *testing.T, c *client.Client, session string, limit time.Duration) {
	t.Helper()
	within(t, limit, "the Run to complete", func() bool {
		got, err := c.Session(t.Context(), session)
		return err == nil && !got.Running && got.Last != nil && got.Last.Status == string(core.RunStatusCompleted)
	})
}

// eventually fails the test when ok does not hold within waitFor.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	within(t, waitFor, what, ok)
}

// within fails the test when ok does not hold within limit.
func within(t *testing.T, limit time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(pollEvery)
	}
}

// isClosed reports whether ch is closed.
func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// callOf is a Tool Call of a tool, with arguments.
func callOf(t *testing.T, id models.ToolCallID, tool string, arguments any) models.ToolCall {
	t.Helper()
	return models.ToolCall{ID: id, ToolID: tool, Arguments: json.RawMessage(asJSON(t, arguments))}
}

// through is a call the model makes with call.
func through(t *testing.T, id models.ToolCallID, tool string, arguments any) models.ToolCall {
	t.Helper()
	return callOf(t, id, models.CallToolName, map[string]any{"name": tool, "parameters": arguments})
}

// resultOf is the text of the Tool Result of a call in a request, or empty.
func resultOf(request models.ModelRequest, id models.ToolCallID) string {
	for _, m := range request.Messages {
		if m.ToolResult != nil && m.ToolResult.CallID == id {
			return models.TextOf(m)
		}
	}
	return ""
}

// offersOpen begins a notice, as a request holds it, that tells of tools.
const offersOpen = "<system:" + postoffice.LetterToolsOffered + ">"

// serverTools names the tools of MCP servers a request tells its model of.
func serverTools(request models.ModelRequest) []string {
	const kind = postoffice.LetterToolsOffered
	messages := slices.Clone(request.Messages)
	for i, m := range messages {
		text, ok := strings.CutPrefix(models.TextOf(m), offersOpen)
		if m.Role != models.RoleNotice || !ok {
			continue
		}
		messages[i] = models.Message{Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: kind},
			Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: strings.TrimSuffix(text, "</system:"+kind+">")}}}
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(postoffice.ToldOffers(messages))) {
		if _, _, ok := contract.MCPToolOf(name); ok {
			out = append(out, name)
		}
	}
	return out
}

// offerNotices counts the notices of a request that tell of tools and hold part.
func offerNotices(request models.ModelRequest, part string) int {
	count := 0
	for _, m := range request.Messages {
		if text := models.TextOf(m); m.Role == models.RoleNotice && strings.HasPrefix(text, offersOpen) && strings.Contains(text, part) {
			count++
		}
	}
	return count
}
