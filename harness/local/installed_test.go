package local_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// TestInstalledMCPFilesystem exercises a separately installed stdio server
// against a temporary folder. The scripted model tries both call paths: through
// the two fixed tools in a Session that began with another server, and directly
// in a new one.
func TestInstalledMCPFilesystem(t *testing.T) {
	t.Parallel()
	bin := os.Getenv("GOTATO_MCP_FILESYSTEM")
	if bin == "" {
		t.Skip("set GOTATO_MCP_FILESYSTEM to the path of mcp-server-filesystem")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "note.txt")
	write(t, file, "ochre-83")
	params := map[string]any{"path": file}
	model := testkit.NewFakeModel(
		testkit.Text("waiting"),
		testkit.ToolCalls(call(t, "lookup", contract.ToolMCPSearch, contract.MCPSearchArgs{Server: "fs"})),
		testkit.ToolCalls(call(t, "via-proxy", contract.ToolCallTool, contract.CallToolArgs{Tool: "fs.read_text_file", Arguments: params})),
		testkit.Text("proxied"),
		testkit.ToolCalls(call(t, "direct", "fs.read_text_file", params)),
		testkit.Text("direct"),
	)
	cfg, workspace := desk(t, model)
	s := start(t, cfg)
	defer s.close()
	ctx := t.Context()
	if _, err := s.client.PutMCPServer(ctx, contract.MCPServer{Name: "vault", URL: vault(t)}); err != nil {
		t.Fatal(err)
	}
	existing, err := s.client.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatal(err)
	}
	s.run(existing.ID, "wait", model, 1)
	if _, err := s.client.PutMCPServer(ctx, contract.MCPServer{Name: "fs", Command: bin, Args: []string{dir}}); err != nil {
		t.Fatal(err)
	}
	info, err := s.client.CheckMCPServer(ctx, "fs")
	if err != nil || info.State != contract.MCPStateConnected {
		t.Fatalf("connect: %v, %v, %v", info.State, info.Error, err)
	}
	t.Logf("discovered %d tools", len(info.Tools))
	s.run(existing.ID, "read via the new server", model, 4)
	write(t, file, "cerulean-52")
	fresh, err := s.client.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatal(err)
	}
	s.run(fresh.ID, "read directly", model, 6)
	req := model.Requests()
	if asJSON(t, req[0].Tools) != asJSON(t, req[1].Tools) {
		t.Fatal("hot reload changed the original tools")
	}
	if !strings.Contains(resultOf(req[2], "lookup"), "fs.read_text_file") {
		t.Fatal("missing tool during discovery")
	}
	if got := resultOf(req[3], "via-proxy"); !strings.Contains(got, "ochre-83") {
		t.Errorf("proxy read %q", got)
	}
	if got := resultOf(req[5], "direct"); !strings.Contains(got, "cerulean-52") {
		t.Errorf("direct read %q", got)
	}
}
