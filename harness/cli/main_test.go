package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/folder"
	"github.com/jinhuang712/gotato/models/catalog"
)

// TestMain runs the Daemon when the test binary is started with the one
// argument daemon, as client.Start starts a program, and runs the tests
// otherwise.
func TestMain(m *testing.M) {
	if isDaemon(os.Args[1:]) {
		os.Exit((Command{}).Execute(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
	// [SECURITY] an unknown command may be a prompt. Only a test that supplies its own home may start a Daemon or find provider credentials.
	keys := []string{"HOME", "USERPROFILE"}
	for _, provider := range catalog.Embedded().Providers {
		keys = append(keys, provider.Env...)
	}
	for _, key := range keys {
		if err := os.Unsetenv(key); err != nil {
			panic(err)
		}
	}
	// The conversations of a folder are told by its real path, and on macOS a temporary folder is under a link.
	_ = os.Setenv("TMPDIR", folder.Real(os.TempDir()))
	m.Run()
}

func TestCLIRequiresExplicitTestCredentialsAndHome(t *testing.T) {
	t.Parallel()
	if _, ok := os.LookupEnv("ANTHROPIC_API_KEY"); ok {
		t.Fatal("CLI tests inherited a provider key")
	}
	if _, err := homeDir(); err == nil {
		t.Fatal("CLI tests inherited a usable home without setting up a fixture")
	}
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

// A model may end its Run after its reasoning alone. The line that is printed is
// empty then, and a note says why.
func TestAnAnswerWithNoWordsIsToldOf(t *testing.T) {
	fakeProvider(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		thought := strings.NewReplacer(`{"type":"text","text":""}`, `{"type":"thinking","thinking":""}`,
			`{"type":"text_delta","text":"pong"}`, `{"type":"thinking_delta","thinking":"nothing to add"}`)
		_, _ = thought.WriteString(w, reply)
	})
	out, notes, err := invoke(context.Background(), "", "--temporary", "--model", model, "ping")
	if err != nil || out != "\n" || notes != "gotato: the model ended without a reply\n" {
		t.Errorf("printed %q and said %q with error %v", out, notes, err)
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

// The words of the command line are the prompt, joined by spaces; with no
// words the prompt is standard input, and when both are supplied they are combined.
func TestThePromptIsTheWordsOrStandardInput(t *testing.T) {
	cases := []struct {
		name  string
		stdin string
		args  []string
		want  string
	}{
		{"words", "", []string{"say", "hello", "there"}, "say hello there"},
		{"standard input", "  what is up\n\n", nil, "what is up"},
		{"words and standard input", "  diff body\n", []string{"review", "this"}, `review this\n\ndiff body`},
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

// With --prompts, standard input is not read.
func TestPromptsFileLeavesStandardInputAlone(t *testing.T) {
	fakeProvider(t, pong)
	prompts := writePrompts(t, "only")
	var out bytes.Buffer
	err := invocation{stdin: failingReader{}, out: &out, notes: io.Discard}.run(context.Background(), []string{"--temporary", "--prompts", prompts})
	if err != nil || out.String() != "pong\n" {
		t.Errorf("printed %q with error %v", out.String(), err)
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
		r := (&options{}).renderer(&out)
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
