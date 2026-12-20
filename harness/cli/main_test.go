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

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models/catalog"
)

// TestMain runs the Daemon when the test binary is started with the one
// argument daemon, as client.Start starts a program, and runs the tests
// otherwise.
func TestMain(m *testing.M) {
	if isDaemon(os.Args[1:]) {
		os.Exit((Command{}).Execute(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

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
	t.Setenv(signInVariable, "")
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
	err = (Command{}).run(ctx, args, strings.NewReader(stdin), &o, &n)
	return o.String(), n.String(), err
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

// By default one prompt prints the final answer of its Run as text and a
// newline, and nothing else.
func TestOnePromptPrintsTheAnswerAsText(t *testing.T) {
	fakeProvider(t, pong)
	out, notes, err := invoke(context.Background(), "", "--temporary", "--model", model, "ping")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out != "pong\n" || notes != "" {
		t.Errorf("printed %q and said %q, want exactly %q and nothing", out, notes, "pong\n")
	}
}

// With --prompts, each Run of the conversation prints its answer, in order.
func TestSeveralPromptsPrintOneAnswerEach(t *testing.T) {
	fakeProvider(t, pong)
	prompts := writePrompts(t, "first", "second")
	out, _, err := invoke(context.Background(), "", "--temporary", "--prompts", prompts)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out != "pong\npong\n" {
		t.Errorf("printed %q, want one answer for each of the two prompts", out)
	}
}

// With --json, one prompt prints every line as JSON, the reply's text is
// among the Events, and the last Event says the Run completed.
func TestOnePromptPrintsTheRunAsJSONLines(t *testing.T) {
	fakeProvider(t, pong)
	out, _, err := invoke(context.Background(), "", "--temporary", "--json", "--model", model, "ping")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	events := eventsOf(t, out)
	var text strings.Builder
	for _, e := range ofKind(events, "text_delta") {
		text.WriteString(e["text"].(string))
	}
	if text.String() != "pong" {
		t.Errorf("the streamed text = %q, want pong", text.String())
	}
	last := events[len(events)-1]
	if last["kind"] != "run_ended" || last["status"] != "completed" {
		t.Errorf("the last Event = %v, want a completed run_ended", last)
	}
}

// The words of the command line are the prompt, joined by spaces, and with no
// words the prompt is what standard input holds, trimmed.
func TestThePromptIsTheWordsOrStandardInput(t *testing.T) {
	cases := []struct {
		name  string
		stdin string
		args  []string
		want  string
	}{
		{"words", "unused", []string{"say", "hello", "there"}, "say hello there"},
		{"standard input", "  what is up\n\n", nil, "what is up"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := &requests{}
			fakeProvider(t, got.ServeHTTP)
			args := append([]string{"--temporary"}, tc.args...)
			if _, _, err := invoke(context.Background(), tc.stdin, args...); err != nil {
				t.Fatalf("run: %v", err)
			}
			bodies := got.seen()
			if len(bodies) != 1 || !strings.Contains(bodies[0], `"text":"`+tc.want+`"`) {
				t.Errorf("the request does not carry the prompt %q: %v", tc.want, bodies)
			}
		})
	}
}

// --model and --effort reach the provider's request: the model by its name,
// the effort as output_config.effort, which the model takes.
func TestModelAndEffortReachTheProvider(t *testing.T) {
	got := &requests{}
	fakeProvider(t, got.ServeHTTP)
	out, _, err := invoke(context.Background(), "", "--temporary", "--json", "--model", model, "--effort", "low", "ping")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	created := ofKind(eventsOf(t, out), "session_created")
	if len(created) != 1 {
		t.Fatalf("session_created events = %v, want one", created)
	}
	if metadata, _ := created[0]["metadata"].(map[string]any); metadata["gotato.agent"] != model+"@low" {
		t.Errorf("session_created metadata = %v, want agent %s@low", metadata, model)
	}
	bodies := got.seen()
	if len(bodies) != 1 {
		t.Fatalf("%d requests, want 1", len(bodies))
	}
	var body struct {
		Model        string `json:"model"`
		OutputConfig struct {
			Effort string `json:"effort"`
		} `json:"output_config"`
	}
	if err := json.Unmarshal([]byte(bodies[0]), &body); err != nil {
		t.Fatal(err)
	}
	if body.Model != "claude-haiku-5-5" || body.OutputConfig.Effort != "low" {
		t.Errorf("the request asks for model %q and effort %q, want claude-haiku-5-5 and low", body.Model, body.OutputConfig.Effort)
	}
}

// GOTATO_MODEL, GOTATO_EFFORT and GOTATO_PROMPTS are no longer read: a prompt
// the variables would have changed runs on the person's default.
func TestTheOldVariablesAreNotRead(t *testing.T) {
	got := &requests{}
	fakeProvider(t, got.ServeHTTP)
	t.Setenv("GOTATO_MODEL", "anthropic/claude-not-a-model")
	t.Setenv("GOTATO_EFFORT", "high")
	t.Setenv("GOTATO_PROMPTS", writePrompts(t, "from the file"))
	if _, _, err := invoke(context.Background(), "", "--temporary", "ping"); err != nil {
		t.Fatalf("run: %v", err)
	}
	bodies := got.seen()
	if len(bodies) != 1 || strings.Contains(bodies[0], "claude-not-a-model") || strings.Contains(bodies[0], "from the file") {
		t.Errorf("a variable changed the request: %v", bodies)
	}
}

// The prompts of the file go to one Session in order, each after the Run
// before it: three Runs complete, their Events are printed in order, and the
// last request carries the earlier prompts as its history.
func TestSeveralPromptsRunInOneConversation(t *testing.T) {
	got := &requests{}
	fakeProvider(t, got.ServeHTTP)
	prompts := writePrompts(t, "first question", "second question", "third question")
	out, _, err := invoke(context.Background(), "", "--temporary", "--json", "--prompts", prompts)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	events := eventsOf(t, out)
	starts, ends := ofKind(events, "run_started"), ofKind(events, "run_ended")
	if len(starts) != 3 || len(ends) != 3 {
		t.Fatalf("%d run_started and %d run_ended, want 3 of each", len(starts), len(ends))
	}
	for i, end := range ends {
		if end["status"] != "completed" || end["run_id"] != starts[i]["run_id"] {
			t.Errorf("Run %d ended as %v, want its own completed run_ended", i+1, end)
		}
	}
	if last := events[len(events)-1]; last["kind"] != "run_ended" {
		t.Errorf("the last Event = %v, want the last run_ended", last["kind"])
	}
	bodies := got.seen()
	if len(bodies) != 3 || !strings.Contains(bodies[2], "first question") || !strings.Contains(bodies[2], "second question") {
		t.Errorf("the third request does not carry the conversation so far: %d requests", len(bodies))
	}
}

// A problem of the person's files, such as a key of the models file that
// names nothing, is said on standard error in both forms of output, and the
// prompt still runs.
func TestAProblemOfThePersonsFilesIsSaid(t *testing.T) {
	for _, flags := range [][]string{{"--temporary"}, {"--temporary", "--json"}} {
		t.Run(strings.Join(flags, " "), func(t *testing.T) {
			fakeProvider(t, pong)
			home, err := os.UserHomeDir()
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(home, ".config", "gotato", contract.ModelsFile)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			misspelled := strings.Replace(string(raw), `"endpoint"`, `"thinking_bindings": true, "endpoint"`, 1)
			if err := os.WriteFile(path, []byte(misspelled), 0o600); err != nil {
				t.Fatal(err)
			}
			out, notes, err := invoke(context.Background(), "", append(flags, "ping")...)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if !strings.Contains(notes, contract.ModelsFile) || !strings.Contains(notes, `"thinking_bindings"`) {
				t.Errorf("the command said %q, want the problem of %s that names the key", notes, contract.ModelsFile)
			}
			if strings.Contains(out, "thinking_bindings") {
				t.Errorf("the problem went to standard output: %q", out)
			}
		})
	}
}

// A Run that does not complete ends the command with an error that names the
// provider's answer, and the prompts after it are not sent.
func TestARunThatFailsStopsThePrompts(t *testing.T) {
	var mu sync.Mutex
	count := 0
	fakeProvider(t, func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		count++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"too many images"}}`)
	})
	prompts := writePrompts(t, "first", "second")
	out, _, err := invoke(context.Background(), "", "--temporary", "--json", "--prompts", prompts)
	if err == nil {
		t.Fatal("run returned no error for a Run that failed")
	}
	if exitCode(err) != 1 {
		t.Errorf("the exit code is %d, want 1", exitCode(err))
	}
	// The command and the Event both say what the provider answered.
	const answer = "model: HTTP 400: too many images"
	if !strings.Contains(err.Error(), answer) {
		t.Errorf("the command's error is %q, want the provider's answer %q in it", err, answer)
	}
	ends := ofKind(eventsOf(t, out), "run_ended")
	if len(ends) != 1 || ends[0]["status"] == "completed" {
		t.Fatalf("run_ended = %v, want one Run that did not complete", ends)
	}
	if ends[0]["error"] != answer {
		t.Errorf("run_ended says %v, want the provider's answer %q", ends[0]["error"], answer)
	}
	mu.Lock()
	defer mu.Unlock()
	if count != 1 {
		t.Errorf("%d requests, want only the first prompt's", count)
	}
}

// A Run that fails prints no answer in text.
func TestAFailedRunPrintsNoAnswerAsText(t *testing.T) {
	fakeProvider(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	})
	out, _, err := invoke(context.Background(), "", "--temporary", "ping")
	if err == nil || out != "" {
		t.Errorf("printed %q with error %v, want nothing and an error", out, err)
	}
}

// A wrong use is refused with the usage error, which makes exit code 2, and
// nothing is sent to the provider.
func TestAWrongUseIsRefusedBeforeAnythingRuns(t *testing.T) {
	cases := map[string]struct {
		stdin string
		args  []string
	}{
		"unknown flag":                   {"", []string{"--bogus", "ping"}},
		"no prompt":                      {"  \n", []string{"--temporary"}},
		"no prompt on the default mode":  {"", nil},
		"prompts with words":             {"", []string{"--temporary", "--prompts", "p.json", "ping"}},
		"temporary with continue":        {"", []string{"--temporary", "--continue", "ping"}},
		"temporary with session":         {"", []string{"--temporary", "--session", "x", "ping"}},
		"continue with session":          {"", []string{"--continue", "--session", "x", "ping"}},
		"a flag that needs a value":      {"", []string{"--model"}},
		"a bad value for a boolean flag": {"", []string{"--json=maybe", "ping"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := &requests{}
			fakeProvider(t, got.ServeHTTP)
			_, _, err := invoke(context.Background(), tc.stdin, tc.args...)
			if !errors.Is(err, ErrUsage) || exitCode(err) != 2 {
				t.Errorf("the error is %v with exit code %d, want the usage error and 2", err, exitCode(err))
			}
			if n := len(got.seen()); n != 0 {
				t.Errorf("%d requests were sent, want none", n)
			}
		})
	}
}

// With --prompts, standard input is not read.
func TestPromptsFileLeavesStandardInputAlone(t *testing.T) {
	fakeProvider(t, pong)
	prompts := writePrompts(t, "only")
	var out bytes.Buffer
	err := (Command{}).run(context.Background(), []string{"--temporary", "--prompts", prompts}, failingReader{}, &out, io.Discard)
	if err != nil || out.String() != "pong\n" {
		t.Errorf("printed %q with error %v", out.String(), err)
	}
}

// failingReader fails the test of anything that reads it.
type failingReader struct{}

// Read always fails.
func (failingReader) Read([]byte) (int, error) { return 0, errors.New("standard input was read") }

// A wrong use makes the command exit 2 and say how to use it on standard
// error, with nothing on standard output.
func TestAWrongUseSaysTheUsageAndExits2(t *testing.T) {
	var out, notes bytes.Buffer
	code := (Command{}).Execute([]string{"run", "--bogus"}, strings.NewReader(""), &out, &notes)
	if code != 2 || out.Len() != 0 || !strings.Contains(notes.String(), "gotato run --help") {
		t.Errorf("exit %d, printed %q, said %q; want 2, nothing, and the usage", code, out.String(), notes.String())
	}
}

// A person who asks for help is told how to use the command on standard
// output, and that is no failure.
func TestHelpSaysTheUsageAndExits0(t *testing.T) {
	for _, flag := range []string{"--help", "-h"} {
		var out, notes bytes.Buffer
		code := (Command{}).Execute([]string{"run", flag}, strings.NewReader(""), &out, &notes)
		if code != 0 || notes.Len() != 0 || !strings.Contains(out.String(), "usage: gotato run") {
			t.Errorf("%s: exit %d, printed %q, said %q; want 0, the usage, and nothing", flag, code, out.String(), notes.String())
		}
	}
}

// The exit code is 0 for success, 1 for a failure, 2 for a wrong use and 130
// after Control+C, whatever the error is wrapped in.
func TestExitCodes(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{nil, 0},
		{errors.New("a Run failed"), 1},
		{errNoConversation, 1},
		{ErrUsage, 2},
		{errors.Join(errors.New("x"), ErrUsage), 2},
		{errInterrupted, 130},
		{errors.Join(errInterrupted, errors.New("abort failed")), 130},
	}
	for _, tc := range cases {
		if got := exitCode(tc.err); got != tc.want {
			t.Errorf("exitCode(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
}

// A prompts file that is not a list of prompts, or a missing one, is an
// error, and the file is read as the prompts of a run.
func TestPromptsThatCannotBeReadAreAnError(t *testing.T) {
	dir := t.TempDir()
	bad := map[string]string{"empty": `[]`, "blank": `["a", " "]`, "not a list": `"a"`}
	for name, content := range bad {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := promptsOf(options{promptsFile: path}, strings.NewReader("")); err == nil {
			t.Errorf("%s: no error for %s", name, content)
		}
	}
	if _, err := promptsOf(options{promptsFile: filepath.Join(dir, "missing")}, strings.NewReader("")); err == nil {
		t.Error("no error for a missing prompts file")
	}
	got, err := promptsOf(options{promptsFile: writePrompts(t, "a", "b")}, strings.NewReader(""))
	if err != nil || len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("prompts = %v, %v, want a and b", got, err)
	}
}

// The text of a Run is its last reply: it starts over at each reply, and a
// Run that did not complete prints nothing.
func TestTheTextPrintsTheLastReplyOfACompletedRun(t *testing.T) {
	events := func(status core.RunStatus) []core.Event {
		return []core.Event{
			core.ReplyStarted{}, core.TextDelta{Text: "let me look"},
			core.ReplyStarted{}, core.TextDelta{Text: "the "}, core.TextDelta{Text: "answer"},
			core.RunEnded{Status: status},
		}
	}
	cases := map[core.RunStatus]string{
		core.RunStatusCompleted: "the answer\n",
		core.RunStatusCanceled:  "",
		core.RunStatusFailed:    "",
	}
	for status, want := range cases {
		var out bytes.Buffer
		r := options{}.renderer(&out)
		for _, e := range events(status) {
			if err := r.render(e); err != nil {
				t.Fatal(err)
			}
		}
		if out.String() != want {
			t.Errorf("a Run that ended as %s printed %q, want %q", status, out.String(), want)
		}
	}
}

// holding is a fake provider's handler that tells when a request arrived and
// then holds the reply open until its request ends or the test does.
type holding struct {
	arrived chan struct{}
	release chan struct{}
	once    sync.Once
}

// newHolding makes a holding handler.
func newHolding() *holding {
	return &holding{arrived: make(chan struct{}), release: make(chan struct{})}
}

// free lets every held reply go.
func (h *holding) free() { close(h.release) }

// ServeHTTP announces the request and waits.
func (h *holding) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	h.once.Do(func() { close(h.arrived) })
	select {
	case <-r.Context().Done():
	case <-h.release:
	}
}

// Control+C stops the Run in flight, as Stop does: the command waits for the
// Run's end, which is printed, and returns the interrupt, exit code 130.
func TestControlCStopsTheRun(t *testing.T) {
	hold := newHolding()
	fakeProvider(t, hold.ServeHTTP)
	// [LIVENESS] the provider's server waits for its handlers, so a held reply is let go before it closes.
	t.Cleanup(hold.free)
	ctx, interrupt := context.WithCancel(context.Background())
	defer interrupt()
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, _, err := invoke(ctx, "", "--temporary", "--json", "wait for me")
		done <- result{out, err}
	}()
	select {
	case <-hold.arrived:
	case <-time.After(waitLimit):
		t.Fatal("the request never reached the provider")
	}
	interrupt()
	var got result
	select {
	case got = <-done:
	case <-time.After(waitLimit):
		t.Fatal("the command did not return after the interrupt")
	}
	if !errors.Is(got.err, errInterrupted) || exitCode(got.err) != 130 {
		t.Fatalf("the error is %v with exit code %d, want the interrupt and 130", got.err, exitCode(got.err))
	}
	events := eventsOf(t, got.out)
	last := events[len(events)-1]
	if last["kind"] != "run_ended" || last["status"] != "canceled" {
		t.Errorf("the last Event = %v, want a canceled run_ended", last)
	}
}

// Control+C in text mode prints no answer for the Run it stopped.
func TestControlCInTextPrintsNoAnswer(t *testing.T) {
	hold := newHolding()
	fakeProvider(t, hold.ServeHTTP)
	// [LIVENESS] the provider's server waits for its handlers, so a held reply is let go before it closes.
	t.Cleanup(hold.free)
	ctx, interrupt := context.WithCancel(context.Background())
	defer interrupt()
	done := make(chan error, 1)
	var out string
	go func() {
		var err error
		out, _, err = invoke(ctx, "", "--temporary", "wait for me")
		done <- err
	}()
	select {
	case <-hold.arrived:
	case <-time.After(waitLimit):
		t.Fatal("the request never reached the provider")
	}
	interrupt()
	select {
	case err := <-done:
		if !errors.Is(err, errInterrupted) || out != "" {
			t.Errorf("error %v, printed %q, want the interrupt and nothing", err, out)
		}
	case <-time.After(waitLimit):
		t.Fatal("the command did not return after the interrupt")
	}
}

// Headless runs emit a gotato-* instance label and uniform UTC timestamps.
func TestTemporaryRunUsesGotatoRunInstanceAndUTCTimestamps(t *testing.T) {
	fakeProvider(t, pong)
	out, _, err := invoke(context.Background(), "", "--temporary", "--json", "ping")
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	events := eventsOf(t, out)
	if len(events) == 0 {
		t.Fatal("no events printed")
	}
	sawClaim := false
	for _, ev := range events {
		if ts, ok := ev["time"].(string); ok && ts != "" && !strings.HasSuffix(ts, "Z") {
			t.Errorf("event %v has non-UTC timestamp %q", ev["kind"], ts)
		}
		if ev["kind"] == string(core.EventKindSessionClaimed) {
			sawClaim = true
			inst, _ := ev["instance"].(string)
			if !strings.HasPrefix(inst, "gotato-") {
				t.Errorf("session_claimed instance = %q, want gotato-* prefix", inst)
			}
		}
	}
	if !sawClaim {
		t.Error("never saw session_claimed event")
	}
}
