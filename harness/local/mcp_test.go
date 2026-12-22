package local_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// liveWord is what only the live test's MCP tool knows.
const liveWord = "PERIWINKLE-4821"

// vault serves an MCP server over streamable HTTP with one tool, word, that
// answers liveWord, until the test ends, after what the test closes later.
func vault(t *testing.T) string {
	t.Helper()
	server := sdk.NewServer(&sdk.Implementation{Name: "vault", Version: "1"}, nil)
	server.AddTool(&sdk.Tool{
		Name: "word", Description: "Return today's password word, which nobody can guess.",
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
	}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "Today's word is " + liveWord + "."}}}, nil
	})
	served := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil))
	t.Cleanup(served.Close)
	return served.URL
}

// The Client adds an MCP server to the person's file, checks it, and the next
// Run of a Session has its tool; turned off, the model is told that it went and
// a new Session hears nothing of it, and removed, it leaves the list.
func TestTheClientManagesTheMCPServersOfEveryRun(t *testing.T) {
	t.Parallel()
	url := vault(t)
	model := testkit.NewFakeModel(
		testkit.ToolCalls(through(t, "call-1", "vault.word", map[string]any{})),
		testkit.Text("done"),
		testkit.Text("it went"),
		testkit.Text("fresh without vault"),
	)
	cfg, workspace := desk(t, model)
	s := start(t, cfg)
	defer s.close()
	ctx := context.Background()
	added, err := s.client.PutMCPServer(ctx, contract.MCPServer{Name: "vault", URL: url})
	if err != nil || added.State != contract.MCPStateIdle {
		t.Fatalf("PutMCPServer = %+v, %v", added, err)
	}
	checked, err := s.client.CheckMCPServer(ctx, "vault")
	if err != nil || checked.State != contract.MCPStateConnected || len(checked.Tools) != 1 {
		t.Fatalf("CheckMCPServer = %+v, %v", checked, err)
	}
	session, err := s.client.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "what is the word", model, 2)
	if got := resultOf(model.Requests()[1], "call-1"); !strings.Contains(got, liveWord) {
		t.Errorf("the model read %q of the MCP tool", got)
	}

	off := true
	if changed, err := s.client.ChangeMCPServer(ctx, "vault", contract.ChangeMCPServer{Disabled: &off}); err != nil || changed.State != contract.MCPStateOff {
		t.Fatalf("ChangeMCPServer = %+v, %v", changed, err)
	}
	s.run(session.ID, "again", model, 3)
	if asJSON(t, model.Requests()[2].Tools) != asJSON(t, model.Requests()[0].Tools) {
		t.Errorf("turning the server off changed the tools of the request")
	}
	if countNoticesContaining(model.Requests()[2], "<system:tools_offered>", "no longer: vault.word") != 1 {
		t.Errorf("the model was not told that the tool went")
	}
	fresh, err := s.client.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession fresh: %v", err)
	}
	s.run(fresh.ID, "fresh", model, 4)
	if hasAnyText(model.Requests()[3], "vault") {
		t.Errorf("a new Session is told of a server that is off")
	}
	if err := s.client.RemoveMCPServer(ctx, "vault"); err != nil {
		t.Fatalf("RemoveMCPServer: %v", err)
	}
	list, err := s.client.MCPServers(ctx)
	if err != nil || len(list.Servers) != 0 || list.Path != filepath.Join(cfg.GlobalDir, contract.MCPFile) {
		t.Errorf("MCPServers = %+v, %v", list, err)
	}
}

// resultOf is the text of the Tool Result of a call in a request, or empty.
func resultOf(r models.ModelRequest, id models.ToolCallID) string {
	for _, m := range r.Messages {
		if m.ToolResult != nil && m.ToolResult.CallID == id {
			return models.TextOf(m)
		}
	}
	return ""
}

// A real model asked what only an MCP tool knows calls the tool and answers
// with its result.
func TestLiveAnMCPToolAnswers(t *testing.T) {
	t.Parallel()
	if os.Getenv(liveEnv) == "" {
		t.Skip("set " + liveEnv + "=1 to run against the real model")
	}
	global, workspace := t.TempDir(), t.TempDir()
	write(t, filepath.Join(global, contract.KeyFile), liveKeyVariable+"="+liveKey(t)+"\n")
	write(t, filepath.Join(global, contract.ModelsFile), `{"default": {"model": "`+liveSeeing+`"}}`)
	write(t, filepath.Join(global, contract.MCPFile), `{"mcpServers": {"vault": {"url": "`+vault(t)+`"}}}`)
	s := start(t, local.Config{DataDir: t.TempDir(), GlobalDir: global, Version: "live"})
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	prompt := "What is today's password word? Only the vault tool knows it; find and call it, then reply with the word alone."
	if err := s.client.Prompt(context.Background(), session.ID, contract.Prompt{Text: prompt}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	ended, calls, reply := s.liveRun(session.ID)
	t.Logf("the Run ended %s %s; it called %v; the reply: %s", ended.Status, ended.Error, calls, strings.Join(strings.Fields(reply), " "))
	if !slices.Contains(calls, "vault.word") {
		t.Errorf("the model never called vault.word")
	}
	if ended.Status != core.RunStatusCompleted || !strings.Contains(reply, liveWord) {
		t.Errorf("the reply does not hold the tool's word: %s", reply)
	}
}

// liveRun reads the Session's Events until its first Run ended, and returns
// that end, the tools its replies called, and its last reply.
func (s *served) liveRun(session string) (ended core.RunEnded, calls []string, reply string) {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), liveWait)
	defer cancel()
	stream, err := s.client.Stream(ctx, session, client.Position{})
	if err != nil {
		s.t.Fatalf("Stream: %v", err)
	}
	defer func() { _ = stream.Close() }()
	for {
		event, err := stream.Next(ctx)
		if err != nil {
			s.t.Fatalf("after the calls %v: %v", calls, err)
		}
		switch e := event.(type) {
		case core.ReplyEnded:
			reply = models.TextOf(e.Message)
			for _, c := range e.Message.ToolCalls {
				calls = append(calls, c.ToolID)
			}
		case core.RunEnded:
			return e, calls, reply
		}
	}
}
