package mcp_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/offertest"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// The tests that need more than this repository run only when their variable is
// set: liveEnv for the real model, with the key under liveKeyVariable, and
// filesystemEnv, the path of an installed mcp-server-filesystem.
const (
	liveEnv         = "GOTATO_LIVE"
	liveKeyVariable = "ANTHROPIC_API_KEY"
	liveWait        = 3 * time.Minute
	filesystemEnv   = "GOTATO_MCP_FILESYSTEM"
)

// A stdio server added to a conversation that goes on is found with pick and
// run with call there, a new Session is told of it by its definitions, and the
// tools a request declares do not change.
func TestAnInstalledMCPServerIsAddedToAConversation(t *testing.T) {
	t.Parallel()
	command := os.Getenv(filesystemEnv)
	if command == "" {
		t.Skip("set " + filesystemEnv + " to the path of mcp-server-filesystem")
	}
	// The server compares real paths, and a temporary directory can be behind a link.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	one, two := filepath.Join(dir, "one.txt"), filepath.Join(dir, "two.txt")
	write(t, one, "ochre-83")
	write(t, two, "cerulean-52")
	const tool = "fs.read_text_file"
	model := testkit.NewFakeModel(
		testkit.Text("begun"),
		testkit.ToolCalls(callOf(t, "find", models.PickToolName, map[string]string{"query": "fs"})),
		testkit.ToolCalls(through(t, "read-one", tool, map[string]string{"path": one})),
		testkit.Text("read"),
		testkit.ToolCalls(through(t, "read-two", tool, map[string]string{"path": two})),
		testkit.Text("read"),
	)
	d := newDesk(t, model, map[string]any{"vault": at(serveVault(t))})
	session := d.session()
	d.run(session, "begin")

	if _, err := d.client.PutMCPServer(t.Context(), contract.MCPServer{Name: "fs", Command: command, Args: []string{dir}}); err != nil {
		t.Fatalf("PutMCPServer: %v", err)
	}
	checked, err := d.client.CheckMCPServer(t.Context(), "fs")
	if err != nil || checked.State != contract.MCPStateConnected {
		t.Fatalf("CheckMCPServer = %+v, %v; want it connected", checked, err)
	}
	d.run(session, "read the first file")
	d.run(d.session(), "read the second file")

	requests := model.Requests()
	if got := resultOf(requests[2], "find"); !strings.Contains(got, tool) {
		t.Errorf("pick answered %q, want the server's tools", got)
	}
	if got := resultOf(requests[3], "read-one"); !strings.Contains(got, "ochre-83") {
		t.Errorf("the conversation read %q of the first file", got)
	}
	if got := offertest.OfServers(requests[4]); !slices.Contains(got, tool) {
		t.Errorf("a new Session is told of %q, want the server's tools by their definitions", got)
	}
	if got := resultOf(requests[5], "read-two"); !strings.Contains(got, "cerulean-52") {
		t.Errorf("a new Session read %q of the second file", got)
	}
	declared := asJSON(t, requests[0].Tools)
	for i, request := range requests {
		if got := asJSON(t, request.Tools); got != declared {
			t.Errorf("request %d declares the tools %s, want those of the first: %s", i+1, got, declared)
		}
	}
}

// The real model runs the tool of a server it is told of by a notice, and
// answers with what only that tool knows.
func TestLiveModelRunsAnMCPTool(t *testing.T) {
	t.Parallel()
	if os.Getenv(liveEnv) == "" {
		t.Skip("set " + liveEnv + "=1 to run against the real model")
	}
	cfg := deskConfig(t, nil)
	cfg.NewModel = nil
	write(t, filepath.Join(cfg.GlobalDir, contract.KeyFile), liveKeyVariable+"="+liveKey(t)+"\n")
	writeServers(t, cfg.GlobalDir, map[string]any{"vault": at(serveVault(t))})
	d := openDesk(t, cfg)
	session := d.session()
	d.prompt(session, "What is today's word of the vault? Answer with the word alone.")
	completedWithin(t, d.client, session, liveWait)
	report, err := d.client.Context(t.Context(), session)
	if err != nil {
		t.Fatalf("Context: %v", err)
	}
	var read bool
	var reply string
	for _, m := range report.Request.Messages {
		switch {
		case m.ToolResult != nil:
			read = read || strings.Contains(models.TextOf(m), vaultWord)
		case m.Role == models.RoleAssistant:
			reply = models.TextOf(m)
		}
	}
	if !read || !strings.Contains(reply, vaultWord) {
		t.Errorf("the model read the word = %v and answered %q, want %s", read, reply, vaultWord)
	}
}

// liveKey is the key of the environment, or of the person's key file.
func liveKey(t *testing.T) string {
	t.Helper()
	if key := os.Getenv(liveKeyVariable); key != "" {
		return key
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(local.DirsOf(home).Global, contract.KeyFile))
	if err != nil {
		t.Fatalf("no key for the live test: %v", err)
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		name, value, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(line), "export "), "=")
		if ok && strings.TrimSpace(name) == liveKeyVariable {
			return strings.Trim(strings.TrimSpace(value), `"'`)
		}
	}
	t.Fatalf("no %s for the live test", liveKeyVariable)
	return ""
}
