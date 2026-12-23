package mcppool

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// The environment that makes the test binary a stdio MCP server: serverEnv
// turns it on, logEnv names the file it notes its start and its exit in, and
// tagEnv is a word its echo tool answers with, so a test tells two
// definitions apart.
const (
	serverEnv = "GOTATO_MCPPOOL_SERVER"
	logEnv    = "GOTATO_MCPPOOL_LOG"
	tagEnv    = "GOTATO_MCPPOOL_TAG"
)

// waitFor is how long a test polls for a state before it fails.
const waitFor = 5 * time.Second

// TestMain lets the test binary be the stdio MCP server of the tests.
func TestMain(m *testing.M) {
	if os.Getenv(serverEnv) != "" {
		note("start")
		err := echoServer(os.Getenv(tagEnv)).Run(context.Background(), &sdk.StdioTransport{})
		note("exit")
		if err != nil {
			os.Exit(1)
		}
		return
	}
	m.Run()
}

// note appends a line to the server's log.
func note(line string) {
	f, err := os.OpenFile(os.Getenv(logEnv), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line + "\n")
	_ = f.Close()
}

// current is what a Run would be given now, held by nothing.
func current(p *Pool) (sets []models.ToolSet) {
	_ = p.sync(nil, func(error) { sets = toolSetsOf(p.liveLocked()) })
	return sets
}

// echoServer is an MCP server with one tool, echo, that answers with its text
// and tag.
func echoServer(tag string) *sdk.Server {
	server := sdk.NewServer(&sdk.Implementation{Name: "echo", Version: "1"}, &sdk.ServerOptions{Instructions: tag})
	schema := map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}}
	server.AddTool(&sdk.Tool{Name: "echo", Description: "Echo the text.\nMore words.", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}, InputSchema: schema},
		func(_ context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			var args struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(req.Params.Arguments, &args)
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "echo: " + args.Text + " (" + tag + ")"}}}, nil
		})
	return server
}

// stdio is the entry of a stdio server run by the test binary, which notes
// its start and exit in log.
func stdio(tag, log string) map[string]any {
	return map[string]any{
		"command": os.Args[0],
		"args":    []string{"-test.run=^$"},
		"env":     map[string]string{serverEnv: "1", logEnv: log, tagEnv: tag},
	}
}

// writeServers writes the file with these servers.
func writeServers(t *testing.T, dir string, servers map[string]any) {
	t.Helper()
	writeRaw(t, dir, map[string]any{"mcpServers": servers})
}

// writeRaw writes doc as the file.
func writeRaw(t *testing.T, dir string, doc any) {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, contract.MCPFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// lines counts the lines of a server's log that say what.
func lines(t *testing.T, log, what string) int {
	t.Helper()
	raw, err := os.ReadFile(log)
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(raw), what+"\n")
}

// newPool is a Pool over dir, closed when the test ends.
func newPool(t *testing.T, dir string) *Pool {
	t.Helper()
	p := New(Config{Dir: dir})
	t.Cleanup(func() { _ = p.Close() })
	return p
}

// admit is a Run's admission: it returns the ToolSets it pinned and the
// release of the pin.
func admit(p *Pool) ([]models.ToolSet, func()) {
	sets, release := p.Pin()
	return sets, release
}

// named finds the ToolSet of a server among sets.
func named(t *testing.T, sets []models.ToolSet, name string) models.ToolSet {
	t.Helper()
	for _, set := range sets {
		if set.Spec().Name == name {
			return set
		}
	}
	t.Fatalf("no ToolSet %s among %d", name, len(sets))
	return nil
}

// echo calls the echo tool of set with text and returns its answer, or the
// error.
func echo(set models.ToolSet, text string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), waitFor)
	defer cancel()
	tools, err := set.Tools(ctx)
	if err != nil {
		return "", err
	}
	for _, tool := range tools {
		if tool.Spec().ID != "echo" {
			continue
		}
		args, _ := json.Marshal(map[string]string{"text": text})
		result, err := tool.Execute(ctx, models.ToolUse{CallID: "c1", ToolID: "echo", Arguments: args}, nil)
		if err != nil {
			return "", err
		}
		if result.Status != models.ToolResultStatusOK {
			return "", errors.New(models.TextOf(models.Message{Parts: result.Content}))
		}
		return models.TextOf(models.Message{Parts: result.Content}), nil
	}
	return "", errors.New("no echo tool")
}

// mustEcho calls echo and fails the test on an error.
func mustEcho(t *testing.T, set models.ToolSet, text string) string {
	t.Helper()
	got, err := echo(set, text)
	if err != nil {
		t.Fatalf("echo %q: %v", text, err)
	}
	return got
}

// eventually fails the test when ok does not hold within waitFor.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitFor)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// info finds one server in the list.
func info(t *testing.T, p *Pool, name string) contract.MCPServerInfo {
	t.Helper()
	for _, s := range p.List().Servers {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no server %s in the list", name)
	return contract.MCPServerInfo{}
}
