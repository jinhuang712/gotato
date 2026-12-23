//go:build unix

package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/harness/internal/folder"
)

// scriptedProvider returns scripted Anthropic SSE streams in order and records
// every incoming request body.
type scriptedProvider struct {
	mu      sync.Mutex
	scripts []string
	bodies  []string
}

func (p *scriptedProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	p.mu.Lock()
	idx := len(p.bodies)
	p.bodies = append(p.bodies, string(body))
	script := reply
	if idx < len(p.scripts) {
		script = p.scripts[idx]
	}
	p.mu.Unlock()
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = io.WriteString(w, script)
}

func (p *scriptedProvider) seen() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.bodies...)
}

const toolReadReply = `event: message_start
data: {"type":"message_start","message":{"id":"msg_tool","type":"message","role":"assistant","content":[],"model":"claude-haiku-5-5","stop_reason":null,"usage":{"input_tokens":3,"output_tokens":0}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_1","name":"read","input":{}}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"note.txt\"}"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":5}}

event: message_stop
data: {"type":"message_stop"}

`

func runCLI(t *testing.T, args ...string) string {
	t.Helper()
	var out, notes strings.Builder
	if code := (Command{}).Execute(args, strings.NewReader(""), &out, &notes); code != 0 {
		t.Fatalf("gotato %v exited %d: %s", args, code, notes.String())
	}
	return out.String()
}

// readResultSeq is the number at which the first of the Session's two Runs
// stored the result of its read, as session history shows it.
func readResultSeq(t *testing.T, sessionID string) uint64 {
	t.Helper()
	var hist sessionHistory
	if err := json.Unmarshal([]byte(runCLI(t, "session", "history", sessionID)), &hist); err != nil {
		t.Fatal(err)
	}
	if len(hist.Runs) != 2 {
		t.Fatalf("history runs = %d, want 2: %+v", len(hist.Runs), hist.Runs)
	}
	var seq uint64
	for _, step := range hist.Runs[0].Steps {
		if step.Kind == "tool_result" && step.Tool == "read" {
			seq = step.Seq
		}
	}
	if seq == 0 {
		t.Fatalf("no read tool_result in Run 1 steps: %+v", hist.Runs[0].Steps)
	}
	return seq
}

// End-to-end CLI workflow: inspect a multi-step session with session history,
// fork mid-Run after a tool result into an isolated workspace via both
// session fork and one-step --resume --fork, and verify each branch continues
// cleanly from that exact point.
func TestCLIMidRunForkWorkflowWithHistoryAndIsolatedWorkspace(t *testing.T) {
	provider := &scriptedProvider{scripts: []string{toolReadReply, reply, reply, reply, reply}}
	home, err := os.MkdirTemp("/tmp", "gf")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	fakeProviderIn(t, provider.ServeHTTP, home)
	t.Cleanup(func() { stopDaemons(t, home) })

	workOrig := t.TempDir()
	workA := t.TempDir()
	workB := t.TempDir()
	if err := os.WriteFile(filepath.Join(workOrig, "note.txt"), []byte("original-content\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Run 1 (calls read on note.txt, then replies) + Run 2.
	var first receipt
	if err := json.Unmarshal([]byte(runCLI(t, "-C", workOrig, "--format", "json", "read note")), &first); err != nil {
		t.Fatal(err)
	}
	runCLI(t, "--resume", first.SessionID, "second question")

	// Inspect history to locate the mid-Run tool_result seq in Run 1.
	toolSeq := readResultSeq(t, first.SessionID)
	at := strconv.FormatUint(toolSeq, 10)

	// Two-step fork: session fork --at --cd --title, then --resume.
	var forkA struct {
		ID        string `json:"id"`
		Workspace string `json:"workspace"`
		Title     string `json:"title"`
	}
	forkOut := runCLI(t, "session", "fork", first.SessionID, "--at", at, "--cd", workA, "--title", "Branch A")
	if err := json.Unmarshal([]byte(forkOut), &forkA); err != nil {
		t.Fatal(err)
	}
	wantA, _ := folder.Resolve(workA)
	if forkA.ID == first.SessionID || forkA.Workspace != wantA || forkA.Title != "Branch A" {
		t.Fatalf("forkA = %+v, want workspace %s title Branch A", forkA, wantA)
	}
	runCLI(t, "--resume", forkA.ID, "branch A prompt")

	// One-step fork: --resume --fork --at --cd --title.
	var branchB receipt
	bOut := runCLI(t, "--resume", first.SessionID, "--fork", "--at", at, "-C", workB, "--title", "Branch B", "--format", "json", "branch B prompt")
	if err := json.Unmarshal([]byte(bOut), &branchB); err != nil {
		t.Fatal(err)
	}
	if branchB.SessionID == first.SessionID || branchB.Status != "completed" {
		t.Fatalf("branchB = %+v", branchB)
	}
	var showB struct {
		Workspace string `json:"workspace"`
		Title     string `json:"title"`
	}
	if err := json.Unmarshal([]byte(runCLI(t, "session", "show", branchB.SessionID)), &showB); err != nil {
		t.Fatal(err)
	}
	wantB, _ := folder.Resolve(workB)
	if showB.Workspace != wantB || showB.Title != "Branch B" {
		t.Fatalf("showB = %+v, want workspace %s title Branch B", showB, wantB)
	}

	// Both forked requests keep original-content from the tool result and omit "second question".
	bodies := provider.seen()
	if len(bodies) != 5 {
		t.Fatalf("provider calls = %d, want 5", len(bodies))
	}
	for i, wantPrompt := range map[int]string{3: "branch A prompt", 4: "branch B prompt"} {
		body := bodies[i]
		if !strings.Contains(body, "original-content") || !strings.Contains(body, wantPrompt) || strings.Contains(body, "second question") {
			t.Errorf("request %d did not branch cleanly at tool_result: %s", i, body)
		}
	}
}
