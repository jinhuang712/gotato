package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models/catalog"
)

// model is the model the tests ask for.
const model = "anthropic/claude-haiku-5-5"

// waitLimit bounds how long a test waits for something to happen.
const waitLimit = 30 * time.Second

// reply is a whole Anthropic Messages stream that says "pong".
const reply = `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"model":"claude-haiku-5-5","stop_reason":null,"usage":{"input_tokens":3,"output_tokens":0}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pong"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}

event: message_stop
data: {"type":"message_stop"}

`

// fakeProvider points the person's models file, under a temporary home, at
// a fake Anthropic endpoint served by handler, with a test key.
func fakeProvider(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	fakeProviderIn(t, handler, t.TempDir())
}

// fakeProviderIn is fakeProvider with the home directory given.
func fakeProviderIn(t *testing.T, handler http.HandlerFunc, home string) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Setenv("HOME", home)
	for _, p := range catalog.Embedded().Providers {
		for _, name := range p.Env {
			t.Setenv(name, "")
		}
	}
	t.Setenv("ANTHROPIC_API_KEY", "test-key")

	dir := filepath.Join(home, ".config", "gotato")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	models := `{"providers": {"anthropic": {"endpoint": "` + server.URL + `/v1/messages"}}}`
	if err := os.WriteFile(filepath.Join(dir, contract.ModelsFile), []byte(models), 0o600); err != nil {
		t.Fatal(err)
	}
}

// pong answers every request with the reply "pong".
func pong(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = io.WriteString(w, reply)
}

// requests is a fake provider's handler that keeps the body of every request
// it gets and answers with "pong".
type requests struct {
	mu     sync.Mutex
	bodies []string
}

// ServeHTTP records the request's body and answers "pong".
func (r *requests) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	r.bodies = append(r.bodies, string(body))
	r.mu.Unlock()
	pong(w, req)
}

// seen is the bodies of the requests so far.
func (r *requests) seen() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.bodies...)
}

// invoke runs the command as run does, with stdin as its standard input, and
// returns what it printed and said.
func invoke(ctx context.Context, stdin string, args ...string) (out, notes string, err error) {
	var o, n bytes.Buffer
	err = invocation{stdin: strings.NewReader(stdin), out: &o, notes: &n}.run(ctx, args)
	return o.String(), n.String(), err
}

// operate runs the operation of args as the program does, against the Daemon of
// c, with stdin as its standard input, and returns what it printed.
func operate(t *testing.T, c *client.Client, stdin io.Reader, args ...string) (string, error) {
	t.Helper()
	op, rest, ok := find(Command{}.operations(), args)
	if !ok {
		return "", ErrUsage
	}
	in, err := op.parse(rest)
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	in.stdin, in.out = stdin, &out
	in.daemon = func(context.Context) (*client.Client, error) { return c, nil }
	err = op.run(t.Context(), in)
	return out.String(), err
}

// says reports whether v, a value read from JSON, is the boolean want, and is
// there.
func says(v any, want bool) bool {
	got, ok := v.(bool)
	return ok && got == want
}

// answerOf is what operate printed, as a T.
func answerOf[T any](t *testing.T, c *client.Client, stdin io.Reader, args ...string) (answer T, err error) {
	t.Helper()
	out, err := operate(t, c, stdin, args...)
	if err != nil {
		return answer, err
	}
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		t.Fatalf("%q printed %q: %v", args, out, err)
	}
	return answer, nil
}

// eventsOf parses the lines printed, failing on one that is not JSON.
func eventsOf(t *testing.T, out string) []map[string]any {
	t.Helper()
	var events []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("a line is not JSON: %v\n%s", err, line)
		}
		events = append(events, event)
	}
	return events
}

// ofKind is the events of one kind.
func ofKind(events []map[string]any, kind string) []map[string]any {
	var out []map[string]any
	for _, e := range events {
		if e["kind"] == kind {
			out = append(out, e)
		}
	}
	return out
}

// writePrompts writes prompts to a file as a JSON array and returns its path.
func writePrompts(t *testing.T, prompts ...string) string {
	t.Helper()
	raw, err := json.Marshal(prompts)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "prompts.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// failingReader fails the test of anything that reads it.
type failingReader struct{}

// Read always fails.
func (failingReader) Read([]byte) (int, error) { return 0, errors.New("standard input was read") }
