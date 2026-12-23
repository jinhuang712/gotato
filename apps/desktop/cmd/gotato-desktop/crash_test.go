//go:build unix

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// crashWait is how long the crash test waits for a step: a Daemon to start
// or die, a tool call to start, or the second Daemon to settle a crashed
// Session after the 10-second heartbeat TTL lapses under parallel test load.
const crashWait = 30 * time.Second

// crashPoll is how often the crash test looks again.
const crashPoll = 20 * time.Millisecond

// crashCall is the ID of the bash call the scripted model makes.
const crashCall = "toolu_crash"

// sse writes one Anthropic stream of events.
func sse(w http.ResponseWriter, events ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, data := range events {
		var kind struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal([]byte(data), &kind)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind.Type, data)
	}
}

// bashStream is an Anthropic stream whose reply calls bash with command.
func bashStream(w http.ResponseWriter, command string) {
	partial := mustJSON(string(mustJSON(contract.BashArgs{Command: command})))
	sse(w,
		`{"type":"message_start","message":{"id":"m1","type":"message","role":"assistant","content":[],"model":"claude-haiku-5-5","usage":{"input_tokens":3,"output_tokens":0}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"`+crashCall+`","name":"`+contract.ToolBash+`","input":{}}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":`+string(partial)+`}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":5}}`,
		`{"type":"message_stop"}`)
}

// mustJSON is v as JSON.
func mustJSON(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

// crashProvider is a fake Anthropic server: its first reply calls bash with
// a command that blocks, and every later one answers "pong". It keeps every
// request body.
type crashProvider struct {
	command string
	mu      sync.Mutex
	bodies  [][]byte
}

func (p *crashProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	p.mu.Lock()
	p.bodies = append(p.bodies, body)
	first := len(p.bodies) == 1
	p.mu.Unlock()
	if first {
		bashStream(w, p.command)
		return
	}
	_, _ = io.WriteString(w, answer)
}

// requests returns the request bodies so far.
func (p *crashProvider) requests() [][]byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([][]byte(nil), p.bodies...)
}

// crashHome makes a short home with a key file and a models file that
// sends Anthropic's requests to provider, sets HOME to it, and empties the
// providers' variables. It returns the home and a workspace in it.
func crashHome(t *testing.T, provider string) (home, workspace string) {
	t.Helper()
	// A socket's path has a small limit, so the home directory is short.
	home, err := os.MkdirTemp("", "gc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "")
	for _, p := range catalog.Embedded().Providers {
		for _, name := range p.Env {
			t.Setenv(name, "")
		}
	}
	dir := filepath.Join(home, ".config", "gotato")
	workspace = filepath.Join(home, "work")
	for _, d := range []string{dir, workspace} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	byName := `{"default": {"model": "anthropic/claude-haiku-5-5"}, "providers": {"anthropic": {"endpoint": "` + provider + `/v1/messages"}}}`
	files := map[string]string{contract.ModelsFile: byName, contract.KeyFile: "ANTHROPIC_API_KEY=test-key\n"}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home, workspace
}

// waitFor polls ok until it holds, or fails the test after crashWait.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(crashWait)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long for %s", what)
		}
		time.Sleep(crashPoll)
	}
}

// watchUntil follows the Session from its start until stop holds for an
// Event, and returns the Events it saw.
func watchUntil(t *testing.T, daemon *client.Client, session string, stop func(core.Event) bool) []core.Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), crashWait)
	defer cancel()
	var seen []core.Event
	done := false
	_ = daemon.Watch(ctx, session, client.Watcher{Apply: func(e core.Event) {
		seen = append(seen, e)
		if !done && stop(e) {
			done = true
			cancel()
		}
	}})
	if !done {
		t.Fatalf("the watch ended before the Event it waited for; it saw %v", kinds(seen))
	}
	return seen
}

// kinds lists the kinds of events.
func kinds(events []core.Event) []core.EventKind {
	out := make([]core.EventKind, 0, len(events))
	for _, e := range events {
		out = append(out, e.Kind())
	}
	return out
}

// killDaemon kills the Daemon with SIGKILL and waits until its socket no
// longer answers.
func killDaemon(t *testing.T, daemon *client.Client) {
	t.Helper()
	status, err := daemon.Status(context.Background())
	if err != nil {
		t.Fatalf("the Daemon's status: %v", err)
	}
	if err := syscall.Kill(status.PID, syscall.SIGKILL); err != nil {
		t.Fatalf("kill the Daemon: %v", err)
	}
	waitFor(t, "the killed Daemon to stop answering", func() bool { return !daemon.Healthy(context.Background()) })
}

// shellOf reads the process ID the blocking command wrote, and makes sure
// its process group is killed when the test ends.
func shellOf(t *testing.T, pidFile string) {
	t.Helper()
	pid := 0
	waitFor(t, "the command to write its process ID", func() bool {
		data, err := os.ReadFile(pidFile)
		if err != nil {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(data)))
		return err == nil && pid > 0
	})
	// [LIVENESS] the shell the killed Daemon left behind is killed with its group.
	t.Cleanup(func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
}

// storedEvents reads every stored Event of the Session from the files.
func storedEvents(t *testing.T, home, session string) []core.Event {
	t.Helper()
	files, err := store.NewFileStore(filepath.Join(home, ".gotato", "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	events, err := store.StoredEvents(context.Background(), files, session, 0, 0)
	if err != nil {
		t.Fatalf("read the Record: %v", err)
	}
	return events
}

// resultsOfCall returns the stored results of the call.
func resultsOfCall(events []core.Event, call models.ToolCallID) []core.ToolResultCommitted {
	var out []core.ToolResultCommitted
	for _, e := range events {
		if r, ok := e.(core.ToolResultCommitted); ok && r.CallID == call {
			out = append(out, r)
		}
	}
	return out
}

// toolResultOf returns the tool_result block a request body holds for call.
func toolResultOf(body []byte, call string) (map[string]any, bool) {
	var request struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal(body, &request) != nil {
		return nil, false
	}
	for _, m := range request.Messages {
		var blocks []map[string]any
		if json.Unmarshal(m.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			if b["type"] == "tool_result" && b["tool_use_id"] == call {
				return b, true
			}
		}
	}
	return nil, false
}

// buildProgram builds the real program into a temporary directory.
func buildProgram(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "gotato-desktop")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build the program: %v\n%s", err, out)
	}
	return bin
}

// A Daemon killed while bash runs leaves a call with no result. The next
// Daemon ends the Run as interrupted and stores the runtime's answer for the
// call, once; the next Prompt sends the model that answer, and nothing runs the
// call again.
func TestAKillDuringAToolCallIsRecorded(t *testing.T) {
	bin := buildProgram(t)
	provider := &crashProvider{}
	server := httptest.NewServer(provider)
	t.Cleanup(server.Close)
	home, workspace := crashHome(t, server.URL)
	pidFile := filepath.Join(home, "shell.pid")
	provider.command = "echo $$ > " + pidFile + "; sleep 60"
	ctx := context.Background()

	first, err := connect(home, bin)
	if err != nil {
		t.Fatalf("start the Daemon: %v", err)
	}
	session, err := first.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Prompt(ctx, session.ID, contract.Prompt{Text: "run the long command"}); err != nil {
		t.Fatal(err)
	}
	watchUntil(t, first, session.ID, func(e core.Event) bool { _, ok := e.(core.ToolStarted); return ok })
	shellOf(t, pidFile)
	killDaemon(t, first)

	second, err := connect(home, bin)
	if err != nil {
		t.Fatalf("start the second Daemon: %v", err)
	}
	t.Cleanup(func() { _ = second.Shutdown(ctx) })
	// The dead Daemon counts as alive until its liveness row lapses, and the
	// new one settles the Session then. The settling ends with the release,
	// which is written after the Run's end.
	loaded := watchUntil(t, second, session.ID, releasedAfterRunEnded())
	checkInterrupted(t, loaded)
	// A second load writes nothing more.
	before := len(storedEvents(t, home, session.ID))
	watchUntil(t, second, session.ID, runEnded)
	if after := len(storedEvents(t, home, session.ID)); after != before {
		t.Fatalf("a second load took the Record from %d to %d Events", before, after)
	}

	if err := second.Prompt(ctx, session.ID, contract.Prompt{Text: "what happened?"}); err != nil {
		t.Fatalf("a prompt after the crash: %v", err)
	}
	ended := 0
	watchUntil(t, second, session.ID, func(e core.Event) bool {
		if _, ok := e.(core.RunEnded); ok {
			ended++
		}
		return ended == 2
	})
	checkNextRequest(t, provider.requests())
	checkNoReplay(t, storedEvents(t, home, session.ID))
}

// releasedAfterRunEnded reports the release of the Session that follows the
// end of a Run.
func releasedAfterRunEnded() func(core.Event) bool {
	ended := false
	return func(e core.Event) bool {
		switch e.(type) {
		case core.RunEnded:
			ended = true
		case core.SessionReleased:
			return ended
		}
		return false
	}
}

// runEnded reports whether e ends a Run.
func runEnded(e core.Event) bool {
	_, ok := e.(core.RunEnded)
	return ok
}

// checkInterrupted checks that the Events a new Daemon serves end the Run
// as interrupted and hold one result of the call, which says that it stopped.
func checkInterrupted(t *testing.T, events []core.Event) {
	t.Helper()
	results := resultsOfCall(events, crashCall)
	if len(results) != 1 {
		t.Fatalf("the Session holds %d stored results of the call, want one; its Events: %v", len(results), kinds(events))
	}
	if result := results[0].Message.ToolResult; result.Code != contract.CauseInterrupted || result.SafeError != record.StoppedToolResult || !result.Executed {
		t.Fatalf("the stored result of the call is %+v, want it stopped with an unknown effect", result)
	}
	var ended *core.RunEnded
	for _, e := range events {
		if r, ok := e.(core.RunEnded); ok {
			ended = &r
		}
	}
	if ended == nil || ended.Status != core.RunStatusFailed || ended.Cause != contract.CauseInterrupted {
		t.Fatalf("the interrupted Run ended as %+v", ended)
	}
}

// checkNextRequest checks that the request after the crash carries the
// runtime's answer for the call: it stopped, and its effect is unknown.
func checkNextRequest(t *testing.T, bodies [][]byte) {
	t.Helper()
	if len(bodies) != 2 {
		t.Fatalf("the model got %d requests, want 2", len(bodies))
	}
	block, ok := toolResultOf(bodies[1], crashCall)
	if !ok {
		t.Fatalf("the request after the crash holds no result of the call: %s", bodies[1])
	}
	if isError, _ := block["is_error"].(bool); !isError || !strings.Contains(string(mustJSON(block["content"])), record.StoppedToolResult) {
		t.Fatalf("the result the model reads is %v", block)
	}
}

// checkNoReplay checks that bash started once in the whole Record.
func checkNoReplay(t *testing.T, events []core.Event) {
	t.Helper()
	started := 0
	for _, e := range events {
		if s, ok := e.(core.ToolStarted); ok && s.ToolID == contract.ToolBash {
			started++
		}
	}
	if started != 1 {
		t.Fatalf("bash started %d times, want 1", started)
	}
}
