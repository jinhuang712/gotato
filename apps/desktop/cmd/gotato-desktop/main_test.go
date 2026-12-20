package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models/catalog"
)

// firstRunWait is how long the test waits for the Daemon to end.
const firstRunWait = 10 * time.Second

// On a machine that never ran Gotato Desktop, with no key set, the window's
// first step starts the real program as a Daemon, and the Daemon serves:
// it lists, it makes a conversation, it refuses a prompt for the missing
// key, it answers the same prompt once the key file is written, and it ends
// when asked.
func TestAFirstRunStartsTheDaemon(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "gotato-desktop")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build the program: %v\n%s", err, out)
	}
	// A socket's path has a small limit, so the home directory is short.
	home, err := os.MkdirTemp("", "gh")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("HOME", home)
	for _, p := range catalog.Embedded().Providers {
		for _, name := range p.Env {
			t.Setenv(name, "")
		}
	}

	ctx := context.Background()
	daemon, err := connect(home, bin)
	if err != nil {
		t.Fatalf("connect on a first run: %v", err)
	}
	t.Cleanup(func() { _ = daemon.Shutdown(ctx) })
	status, err := daemon.Status(ctx)
	if err != nil || status.PID == os.Getpid() || status.DataDir != filepath.Join(home, ".gotato") {
		t.Fatalf("the Daemon's status is %+v (%v)", status, err)
	}
	listed, err := daemon.Catalog(ctx, home)
	if err != nil || listed.KeySet || len(listed.Providers) == 0 || len(listed.Models) != 0 {
		t.Fatalf("the catalog is %+v (%v), want providers and no model with no key", listed, err)
	}
	session, err := daemon.NewSession(ctx, contract.NewSession{Workspace: home})
	if err != nil {
		t.Fatalf("a new conversation: %v", err)
	}
	err = daemon.Prompt(ctx, session.ID, contract.Prompt{Text: "hello"})
	if !client.IsCode(err, contract.CodeNoKey) {
		t.Fatalf("a prompt with no key: %v, want the code %s", err, contract.CodeNoKey)
	}
	writeKey(t, home, session.ID, daemon)
	if err := daemon.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	deadline := time.Now().Add(firstRunWait)
	for daemon.Healthy(ctx) {
		if time.Now().After(deadline) {
			t.Fatal("the Daemon still answers after a shutdown")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// answer is a whole Anthropic Messages stream that says "pong".
const answer = "event: message_start\n" +
	`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","content":[],"model":"claude-haiku-5-5","stop_reason":null,"usage":{"input_tokens":3,"output_tokens":0}}}` + "\n\n" +
	"event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n" +
	"event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pong"}}` + "\n\n" +
	"event: content_block_stop\n" + `data: {"type":"content_block_stop","index":0}` + "\n\n" +
	"event: message_delta\n" + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}` + "\n\n" +
	"event: message_stop\n" + `data: {"type":"message_stop"}` + "\n\n"

// writeKey does what the window's banner asks of the person: it writes the
// key file while the Daemon runs, sends again, and waits for the reply. The
// models file sends Anthropic's requests to a server of this test.
func writeKey(t *testing.T, home, session string, daemon *client.Client) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("x-api-key"); got != "key-from-the-file" {
			t.Errorf("the provider got the key %q, want the file's", got)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(server.Close)
	dir := filepath.Join(home, ".config", "gotato")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	models := `{"default": {"model": "anthropic/claude-haiku-5-5"}, "providers": {"anthropic": {"endpoint": "` + server.URL + `/v1/messages"}}}`
	if err := os.WriteFile(filepath.Join(dir, contract.ModelsFile), []byte(models), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, contract.KeyFile), []byte("ANTHROPIC_API_KEY=key-from-the-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), firstRunWait)
	defer cancel()
	if err := daemon.Prompt(ctx, session, contract.Prompt{Text: "hello"}); err != nil {
		t.Fatalf("a prompt once the key file is written: %v", err)
	}
	if got := reply(ctx, t, daemon, session); got != "pong" {
		t.Errorf("the reply is %q, want pong", got)
	}
	listed, err := daemon.Catalog(ctx, home)
	if err != nil || !listed.KeySet || listed.DefaultModel != "anthropic/claude-haiku-5-5" {
		t.Errorf("the catalog is %+v (%v), want the key set and the file's default", listed, err)
	}
}

// reply watches the conversation until its Run ends and returns the text of
// the Run's last reply.
func reply(ctx context.Context, t *testing.T, daemon *client.Client, session string) string {
	t.Helper()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	state := timeline.New()
	ended := false
	err := daemon.Watch(ctx, session, client.Watcher{Apply: func(e core.Event) {
		state.Apply(e)
		if _, ok := e.(core.RunEnded); ok {
			ended = true
			cancel()
		}
	}})
	if !ended {
		t.Fatalf("the Run did not end: %v", err)
	}
	text := ""
	for _, item := range state.Items() {
		if item.Kind == timeline.ItemReply {
			text = item.Text
		}
	}
	return text
}

// usageLines is how many lines the usage has.
const usageLines = 3

// The command names are explicit so an unknown argument never opens the window.
func TestAnUnknownArgumentIsRefused(t *testing.T) {
	for _, c := range []struct {
		args []string
		want command
		ok   bool
	}{
		{nil, commandWindow, true},
		{[]string{"daemon"}, commandDaemon, true},
		{[]string{"help"}, commandHelp, true},
		{[]string{"config", "list"}, commandConfig, true},
		{[]string{"--daemon"}, "", false},
		{[]string{"daemon", "--help"}, "", false},
	} {
		got, err := commandOf(c.args)
		if got != c.want || (err == nil) != c.ok {
			t.Errorf("commandOf(%q) = %q, %v", c.args, got, err)
		}
	}
	if lines := strings.Split(strings.TrimSuffix(usage, "\n"), "\n"); len(lines) != usageLines {
		t.Errorf("the usage is %d lines, want %d", len(lines), usageLines)
	}
}
