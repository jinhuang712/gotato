package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/eval/internal/clitest"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wiretest"
)

type cliRunCapture struct {
	code                 int
	stdout, stderr, file string
}

func (c cliRunCapture) check(code int, stderr, file string) error {
	if c.code != code {
		return fmt.Errorf("exit code = %d, want %d (stderr %q)", c.code, code, c.stderr)
	}
	if c.stderr != stderr {
		return fmt.Errorf("stderr = %q, want %q", c.stderr, stderr)
	}
	if c.file != file {
		return fmt.Errorf("last-answer file = %q, want %q", c.file, file)
	}
	return nil
}

func TestCLIContractRun(t *testing.T) {
	bin, err := BuildGotato(t.Context(), "../../harness", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(wiretest.New(wiretest.WithMaxOutput(1_000_000)))
	t.Cleanup(server.Close)
	const (
		first   = "fake: 第一行 🌿"
		second  = "fake: deuxième ligne"
		pair    = `["第一行 🌿","deuxième ligne"]`
		refuse  = `["第一行 🌿","[quirk:contract-refusal]"]`
		message = `the Run ended as failed: model_failure: model: HTTP 400: fakemodel: unknown quirk "contract-refusal"`
	)
	run := func(t *testing.T, stdin string, args ...string) cliRunCapture {
		t.Helper()
		home := personHome(t, nil)
		if err := clitest.Configure(home, server.URL); err != nil {
			t.Fatal(err)
		}
		answer := filepath.Join(home, "answer")
		if err := os.WriteFile(answer, []byte("previous file"), 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		flags := []string{"--temporary", "--model", clitest.Model, "-o", answer}
		cmd := exec.CommandContext(ctx, bin, append(flags, args...)...)
		cmd.Dir = home
		cmd.Env = clitest.Env(home, server.URL)
		cmd.Stdin = strings.NewReader(stdin)
		var out, notes bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &notes
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || ctx.Err() != nil {
				t.Fatalf("run gotato: %v, %v\nstdout: %s\nstderr: %s", err, ctx.Err(), &out, &notes)
			}
		}
		file, err := os.ReadFile(answer)
		if err != nil {
			t.Fatal(err)
		}
		return cliRunCapture{cmd.ProcessState.ExitCode(), out.String(), notes.String(), string(file)}
	}
	t.Run("text", func(t *testing.T) {
		got := run(t, pair, "--prompts", "-")
		if err := got.check(0, "", second); err != nil {
			t.Fatal(err)
		}
		if got.stdout != first+"\n"+second+"\n" {
			t.Fatalf("stdout = %q, want exactly the two ordered answers", got.stdout)
		}
	})
	t.Run("receipt", func(t *testing.T) {
		got := run(t, pair, "--format", "json", "--prompts", "-")
		if err := got.check(0, "", second); err != nil {
			t.Fatal(err)
		}
		got.requireReceipt(t, "completed", second, "", cliRunWant{"completed", first}, cliRunWant{"completed", second})
	})
	t.Run("second prompt fails", func(t *testing.T) {
		got := run(t, refuse, "--format", "json", "--prompts", "-")
		if err := got.check(1, "gotato: "+message+"\n", first); err != nil {
			t.Fatal(err)
		}
		got.requireReceipt(t, "failed", first, message, cliRunWant{"completed", first}, cliRunWant{"failed", ""})
	})
	want := []cliRunWant{{"completed", first}, {"completed", second}}
	t.Run("JSONL format", func(t *testing.T) {
		got := run(t, pair, "--format", "jsonl", "--prompts", "-")
		if err := checkCLIStream(got, 0, "", second, want); err != nil {
			t.Fatalf("%v\n%s", err, got.stdout)
		}
		checkCLIStreamNegativeControls(t, got, want)
	})
	t.Run("JSON alias", func(t *testing.T) {
		got := run(t, pair, "--json", "--prompts", "-")
		if err := checkCLIStream(got, 0, "", second, want); err != nil {
			t.Fatalf("%v\n%s", err, got.stdout)
		}
		got = run(t, refuse, "--json", "--prompts", "-")
		wantFailed := []cliRunWant{{"completed", first}, {"failed", ""}}
		if err := checkCLIStream(got, 1, "gotato: "+message+"\n", first, wantFailed); err != nil {
			t.Fatalf("%v\n%s", err, got.stdout)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		got := run(t, "", "--timeout", "2s", "--format", "json", "[quirk:delay=15s] wait")
		const message = "context deadline exceeded"
		if err := got.check(124, "gotato: "+message+"\n", "previous file"); err != nil {
			t.Fatal(err)
		}
		got.requireReceipt(t, "deadline_exceeded", "", message, cliRunWant{"canceled", ""})
	})
}

type cliRunWant struct {
	status, answer string
}

func (got cliRunCapture) requireReceipt(t *testing.T, status, answer, message string, runs ...cliRunWant) {
	t.Helper()
	var receipt struct {
		SessionID string `json:"session_id"`
		Temporary bool   `json:"temporary"`
		Status    string `json:"status"`
		Answer    string `json:"answer"`
		Error     string `json:"error"`
		Runs      []struct {
			ID     string       `json:"run_id"`
			Status string       `json:"status"`
			Answer string       `json:"answer"`
			Usage  models.Usage `json:"usage"`
		} `json:"runs"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &receipt); err != nil || !utf8.ValidString(got.stdout) {
		t.Fatalf("receipt = %q: %v", got.stdout, err)
	}
	if receipt.SessionID == "" || !receipt.Temporary || receipt.Status != status ||
		receipt.Answer != answer || receipt.Error != message || len(receipt.Runs) != len(runs) {
		t.Fatalf("unexpected receipt: %s", got.stdout)
	}
	ids := make(map[string]bool)
	for i, run := range receipt.Runs {
		if run.ID == "" || ids[run.ID] || run.Status != runs[i].status || run.Answer != runs[i].answer ||
			(run.Status == "completed" && (run.Usage.InputTokens == 0 || run.Usage.OutputTokens == 0)) {
			t.Errorf("unexpected run %d: %+v", i+1, run)
		}
		ids[run.ID] = true
	}
}

// checkCLIStream checks every line as an external consumer would, including
// the session and run that own each answer and the terminal event.
func checkCLIStream(c cliRunCapture, code int, stderr, file string, runs []cliRunWant) error {
	if err := c.check(code, stderr, file); err != nil {
		return err
	}
	out, ok := strings.CutSuffix(c.stdout, "\n")
	if !ok {
		return errors.New("stdout JSONL has no final newline")
	}
	var sessionID, runID, reply, lastKind string
	var deltas strings.Builder
	seen := make(map[string]bool)
	finished := 0
	for i, line := range strings.Split(out, "\n") {
		var event struct {
			Kind      string         `json:"kind"`
			SessionID string         `json:"session_id"`
			RunID     string         `json:"run_id"`
			Status    string         `json:"status"`
			Text      string         `json:"text"`
			Message   models.Message `json:"message"`
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil || !utf8.ValidString(line) {
			return fmt.Errorf("stdout JSONL line %d is malformed: %v", i+1, err)
		}
		if event.Kind == "session_created" && sessionID == "" {
			sessionID = event.SessionID
		}
		if event.Kind == "" || sessionID == "" || event.SessionID != sessionID {
			return fmt.Errorf("stdout JSONL line %d has missing or wrong event session", i+1)
		}
		lastKind = event.Kind
		if event.Kind == "run_started" {
			if runID != "" || event.RunID == "" || seen[event.RunID] || finished >= len(runs) {
				return fmt.Errorf("unexpected run_started at line %d", i+1)
			}
			runID, reply = event.RunID, ""
			deltas.Reset()
			seen[runID] = true
		}
		if event.RunID != "" && event.RunID != runID {
			return fmt.Errorf("stdout JSONL line %d has wrong run ID", i+1)
		}
		switch event.Kind {
		case "text_delta", "reply_ended", "run_ended":
			if event.RunID == "" {
				return fmt.Errorf("stdout JSONL line %d has missing run ID", i+1)
			}
		}
		switch event.Kind {
		case "text_delta":
			deltas.WriteString(event.Text)
		case "reply_ended":
			if string(event.Message.RunID) != runID {
				return fmt.Errorf("stdout JSONL line %d has wrong reply run ID", i+1)
			}
			reply = models.TextOf(event.Message)
		case "run_ended":
			want := runs[finished]
			if event.Status != want.status {
				return fmt.Errorf("run %d terminal status = %q, want %q", finished+1, event.Status, want.status)
			}
			if reply != want.answer || deltas.String() != want.answer {
				return fmt.Errorf("run %d answer or deltas differ: %q and %q, want %q", finished+1, reply, deltas.String(), want.answer)
			}
			finished++
			runID = ""
		}
	}
	if finished != len(runs) {
		return fmt.Errorf("found %d terminal events, want %d", finished, len(runs))
	}
	if lastKind != "run_ended" {
		return fmt.Errorf("final JSONL event = %q, want run_ended", lastKind)
	}
	return nil
}

func checkCLIStreamNegativeControls(t *testing.T, actual cliRunCapture, runs []cliRunWant) {
	t.Helper()
	endKind := `"kind":"run_ended"`
	lines := strings.Split(actual.stdout, "\n")
	middle := lines[len(lines)/2]
	without := func(kind string) string {
		var kept []string
		for _, line := range lines {
			if !strings.Contains(line, kind) {
				kept = append(kept, line)
			}
		}
		return strings.Join(kept, "\n")
	}
	controls := []struct {
		name, reason string
		mutate       func(*cliRunCapture)
	}{
		{"nonzero despite successful events", "exit code", func(c *cliRunCapture) { c.code = 1 }},
		{"malformed middle line", "malformed", func(c *cliRunCapture) {
			c.stdout = strings.Replace(c.stdout, middle, "{", 1)
		}},
		{"missing terminal", "terminal events", func(c *cliRunCapture) {
			c.stdout = c.stdout[:strings.LastIndex(c.stdout, "\n{"+endKind)+1]
		}},
		{"diagnostic on stdout", "wrong event session", func(c *cliRunCapture) {
			c.stdout += "{\"kind\":\"failure\",\"error\":\"diagnostic\"}\n"
		}},
		{"wrong last file", "last-answer file", func(c *cliRunCapture) { c.file = "previous file" }},
		{"missing answer", "answer or deltas differ", func(c *cliRunCapture) {
			c.stdout = without(`"kind":"reply_ended"`)
		}},
		{"wrong session", "wrong event session", func(c *cliRunCapture) {
			end := strings.Index(c.stdout, endKind)
			c.stdout = c.stdout[:end] + strings.Replace(c.stdout[end:], `"session_id":"`, `"session_id":"wrong-`, 1)
		}},
	}
	for _, tc := range controls {
		t.Run(tc.name, func(t *testing.T) {
			bad := actual
			tc.mutate(&bad)
			if err := checkCLIStream(bad, 0, "", actual.file, runs); err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("got %v, want rejection for %s", err, tc.reason)
			}
		})
	}
}
