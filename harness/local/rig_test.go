package local_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// waitFor is how long a test polls for a state before it fails. Only a hang
// should reach it: a Run writes to the disk at each step, and a prompt with a
// helper took 8 seconds beside other programs that kept the disk busy.
const waitFor = 30 * time.Second

// pollEvery is how often a test looks at a state it waits for.
const pollEvery = 5 * time.Millisecond

// workspaceRule is the rule a desk's Workspace starts with.
const workspaceRule = "This folder holds notes."

// desk makes the directories of a local harness with a test key, a rule of
// the Global layer and a rule of the Workspace, and returns the Config of a
// harness on them whose every model is model, and the Workspace.
func desk(t *testing.T, model models.Model) (cfg local.Config, workspace string) {
	t.Helper()
	data, global, workspace := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, filepath.Join(global, contract.KeyFile), "ANTHROPIC_API_KEY=test-key\n")
	write(t, filepath.Join(global, contract.ModelsFile), `{"default": {"model": "anthropic/claude-haiku-5-5", "effort": "xhigh"}}`)
	write(t, filepath.Join(global, "AGENTS.md"), "Answer in one line.\n")
	write(t, filepath.Join(workspace, "AGENTS.md"), workspaceRule+"\n")
	return local.Config{
		DataDir: data, GlobalDir: global, Version: "test",
		NewModel: func(string, string) (models.Model, error) { return model, nil },
	}, workspace
}

// call is a Tool Call of the tool with arguments.
func call(t *testing.T, id models.ToolCallID, tool string, arguments any) models.ToolCall {
	t.Helper()
	raw, err := json.Marshal(arguments)
	if err != nil {
		t.Fatal(err)
	}
	return models.ToolCall{ID: id, ToolID: tool, Arguments: raw}
}

// served is one local harness behind an HTTP server, and a Client of it.
type served struct {
	t      *testing.T
	local  *local.Local
	server *httptest.Server
	client *client.Client
}

// start assembles a local harness and serves it.
func start(t *testing.T, cfg local.Config) *served {
	t.Helper()
	l, err := local.New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	server := httptest.NewServer(l.Handler())
	return &served{t: t, local: l, server: server, client: client.New(client.Config{BaseURL: server.URL})}
}

// run sends a Prompt and waits until the model was called calls times in all
// and no Run is left.
func (s *served) run(session, text string, model *testkit.FakeModel, calls int) {
	s.t.Helper()
	s.prompt(session, contract.Prompt{Text: text}, model, calls)
}

// prompt is run for a Prompt that says more than its text.
func (s *served) prompt(session string, p contract.Prompt, model *testkit.FakeModel, calls int) {
	s.t.Helper()
	if err := s.client.Prompt(context.Background(), session, p); err != nil {
		s.t.Fatalf("Prompt %q: %v", p.Text, err)
	}
	deadline := time.Now().Add(waitFor)
	for model.Calls() < calls || s.local.Leases().Runs > 0 {
		if time.Now().After(deadline) {
			s.t.Fatalf("after %q: %d model calls and %d Runs, want %d and 0", p.Text, model.Calls(), s.local.Leases().Runs, calls)
		}
		time.Sleep(pollEvery)
	}
}

// eventually fails the test when ok does not hold within waitFor.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitFor)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(pollEvery)
	}
}

// close ends the server and the harness.
func (s *served) close() {
	s.t.Helper()
	s.server.CloseClientConnections()
	s.server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), waitFor)
	defer cancel()
	if err := s.local.Close(ctx); err != nil {
		s.t.Fatalf("Close: %v", err)
	}
}

// write writes a file of a test.
func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// asJSON is v as JSON, to compare two values and to show them.
func asJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
