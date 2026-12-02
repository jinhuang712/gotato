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

// waitFor is how long a test polls for a state before it fails.
const waitFor = 5 * time.Second

// pollEvery is how often a test looks at a state it waits for.
const pollEvery = 5 * time.Millisecond

// A Session that left memory sends what it would have sent from memory. The
// harness ends, another starts on the same directories, and the next request
// begins with every Message of the request before it, under the same
// instruction and the same tools: the provider's cache follows the request,
// which is built from the Record, so a Session held in memory keeps no cache
// warm.
func TestARequestAfterARestartExtendsTheOneBeforeIt(t *testing.T) {
	data, global, workspace := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, filepath.Join(global, contract.KeyFile), "ANTHROPIC_API_KEY=test-key\n")
	write(t, filepath.Join(global, contract.ModelsFile), `{"default": {"model": "anthropic/claude-haiku-5-5", "effort": "xhigh"}}`)
	write(t, filepath.Join(global, "AGENTS.md"), "Answer in one line.\n")
	write(t, filepath.Join(workspace, "AGENTS.md"), "This folder holds notes.\n")
	write(t, filepath.Join(workspace, "note.txt"), "a note\n")
	arguments, err := json.Marshal(contract.ReadArgs{Path: "note.txt"})
	if err != nil {
		t.Fatal(err)
	}
	model := testkit.NewFakeModel(
		testkit.ToolCalls(models.ToolCall{ID: "call-1", ToolID: contract.ToolRead, Arguments: arguments}),
		testkit.Text("one"),
		testkit.Text("two"),
		testkit.Text("three"),
	)
	cfg := local.Config{
		DataDir: data, GlobalDir: global, Version: "test",
		NewModel: func(string, string) (models.Model, error) { return model, nil },
	}

	first := start(t, cfg)
	session, err := first.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	first.run(session.ID, "read the note", model, 2)
	first.run(session.ID, "again", model, 3)
	first.close()

	second := start(t, cfg)
	second.run(session.ID, "once more", model, 4)
	second.close()

	requests := model.Requests()
	if len(requests[0].Tools) == 0 || requests[0].SystemInstructions == "" {
		t.Fatalf("the first request carries %d tools and an instruction of %d bytes, want both", len(requests[0].Tools), len(requests[0].SystemInstructions))
	}
	for i, step := range []string{"a tool result, in memory", "the next Run, in memory", "the next Run, after a restart"} {
		before, after := requests[i], requests[i+1]
		if after.SystemInstructions != before.SystemInstructions {
			t.Errorf("%s: the instruction changed:\n%s\nwas\n%s", step, after.SystemInstructions, before.SystemInstructions)
		}
		if got, want := asJSON(t, after.Tools), asJSON(t, before.Tools); got != want {
			t.Errorf("%s: the tools changed:\n%s\nwas\n%s", step, got, want)
		}
		if len(after.Messages) <= len(before.Messages) {
			t.Fatalf("%s: %d Messages after %d, want more", step, len(after.Messages), len(before.Messages))
		}
		if got, want := asJSON(t, after.Messages[:len(before.Messages)]), asJSON(t, before.Messages); got != want {
			t.Errorf("%s: the request does not begin with the one before it:\n%s\nwas\n%s", step, got, want)
		}
	}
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
	if err := s.client.Prompt(context.Background(), session, contract.Prompt{Text: text}); err != nil {
		s.t.Fatalf("Prompt %q: %v", text, err)
	}
	deadline := time.Now().Add(waitFor)
	for model.Calls() < calls || s.local.Leases().Runs > 0 {
		if time.Now().After(deadline) {
			s.t.Fatalf("after %q: %d model calls and %d Runs, want %d and 0", text, model.Calls(), s.local.Leases().Runs, calls)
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
