package sandbox

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// testSession is the Session most tests run as.
const testSession models.SessionID = "s1"

// waitFor is how long a test polls for a condition before it fails.
const waitFor = 10 * time.Second

// newTestSandbox returns a Sandbox whose every Session works in one
// temporary workspace, and that workspace.
func newTestSandbox(t *testing.T) (*Sandbox, string) {
	t.Helper()
	ws := t.TempDir()
	s, err := New(Config{
		Workspace:  func(models.SessionID) (string, error) { return ws, nil },
		ScratchDir: filepath.Join(t.TempDir(), "scratch"),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return s, ws
}

// localShellOf returns the shell of this machine that s runs its commands in.
func localShellOf(t *testing.T, s *Sandbox) *localShell {
	t.Helper()
	shell, ok := s.backend.Executor.(*localShell)
	if !ok {
		t.Fatalf("the backend is %T, want the local shell", s.backend.Executor)
	}
	return shell
}

// toolOf returns the Sandbox tool with the given ID.
func toolOf(t *testing.T, s *Sandbox, id string) models.Tool {
	t.Helper()
	for _, candidate := range s.Tools() {
		if candidate.Spec().ID == id {
			return candidate
		}
	}
	t.Fatalf("no tool %q", id)
	return nil
}

// call runs one tool call with args as its JSON arguments and fails the test
// on a Go error.
func call(t *testing.T, s *Sandbox, id string, args any) models.ToolResult {
	t.Helper()
	result, err := callWith(t, s, toolCall{id: id, args: args})
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return result
}

// toolCall is one call a test makes. A nil ctx is context.Background and an
// empty session is testSession.
type toolCall struct {
	ctx      context.Context
	session  models.SessionID
	id       string
	args     any
	progress models.ToolProgressFunc
}

// callWith runs c and returns what the tool returned.
func callWith(t *testing.T, s *Sandbox, c toolCall) (models.ToolResult, error) {
	t.Helper()
	raw, err := json.Marshal(c.args)
	if err != nil {
		t.Fatalf("marshal arguments: %v", err)
	}
	if c.ctx == nil {
		c.ctx = context.Background()
	}
	if c.session == "" {
		c.session = testSession
	}
	use := models.ToolUse{SessionID: c.session, CallID: "c1", ToolID: c.id, Arguments: raw}
	return toolOf(t, s, c.id).Execute(c.ctx, use, c.progress)
}

// textOf joins the text parts of a result.
func textOf(r models.ToolResult) string {
	var b strings.Builder
	for _, part := range r.Content {
		if part.Kind == models.ContentKindText {
			b.WriteString(part.Text)
		}
	}
	return b.String()
}

// wantStatus fails the test when r does not have status.
func wantStatus(t *testing.T, r models.ToolResult, status models.ToolResultStatus) {
	t.Helper()
	if r.Status != status {
		t.Fatalf("status = %q, want %q; text:\n%s", r.Status, status, textOf(r))
	}
}

// wantContains fails the test when the result text lacks any of parts.
func wantContains(t *testing.T, r models.ToolResult, parts ...string) {
	t.Helper()
	text := textOf(r)
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Fatalf("text lacks %q:\n%s", part, text)
		}
	}
}

// writeFile writes content to path, creating its parents, and fails the test
// on an error.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// readFile returns the content of path and fails the test on an error.
// cutNote returns the line of text that says an output was cut, and the file
// it names for the whole output.
func cutNote(t *testing.T, text string) (note, saved string) {
	t.Helper()
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "[Output cut here: ") {
			_, saved, _ = strings.Cut(strings.TrimSuffix(line, "]"), "All of it: ")
			return line, saved
		}
	}
	t.Fatalf("the output was not cut:\n%.200s", text)
	return "", ""
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// poll waits until cond holds, and fails the test past waitFor.
func poll(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitFor)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
