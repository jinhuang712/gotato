package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

func renderEvents(t *testing.T, r renderer, events ...core.Event) {
	t.Helper()
	for _, event := range events {
		if err := r.render(event); err != nil {
			t.Fatal(err)
		}
	}
}

func noWarning(string) {}

func TestReceiptAfterFailedSecondRun(t *testing.T) {
	var out bytes.Buffer
	o := options{format: "json", temporary: true, output: filepath.Join(t.TempDir(), "answer")}
	r, finish := o.outputFor(&out, "session", noWarning)
	renderEvents(t, r,
		core.TextDelta{Text: "partial"},
		core.ReplyEnded{Message: models.AssistantMessage("first")},
		core.RunEnded{RunID: "one", Status: core.RunStatusCompleted, Turns: 1, Usage: models.Usage{InputTokens: 42}},
		core.TextDelta{Text: "unfinished"},
		core.RunEnded{RunID: "two", Status: core.RunStatusFailed, Error: "refused"},
	)
	failure := errors.New("command failed")
	if err := finish(failure); !errors.Is(err, failure) {
		t.Fatalf("lost failure: %v", err)
	}
	var got receipt
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := receipt{
		SessionID: "session", Temporary: true, Status: core.RunStatusFailed, Answer: "first", Error: failure.Error(),
		Runs: []runReceipt{
			{RunID: "one", Status: core.RunStatusCompleted, Answer: "first", Turns: 1, Usage: models.Usage{InputTokens: 42}},
			{RunID: "two", Status: core.RunStatusFailed, Error: "refused"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("receipt %s", out.String())
	}
	checkAnswerFile(t, o.output, "first")
}

func checkAnswerFile(t *testing.T, path, want string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Fatalf("answer %q, %v", got, err)
	}
}

func TestJSONLWithLastMessage(t *testing.T) {
	for _, o := range []options{{format: formatJSONL}, {format: formatJSONL, temporary: true}} {
		var out, want bytes.Buffer
		o.output = filepath.Join(t.TempDir(), "answer")
		r, finish := o.outputFor(&out, "session", noWarning)
		for _, answer := range []string{"first", "last"} {
			for _, event := range []core.Event{core.TextDelta{Text: answer}, core.RunEnded{Status: core.RunStatusCompleted}} {
				line, err := core.MarshalEvent(event)
				if err != nil {
					t.Fatal(err)
				}
				want.Write(line)
				want.WriteByte('\n')
				renderEvents(t, r, event)
				if out.String() != want.String() {
					t.Fatalf("stream %s", out.String())
				}
			}
		}
		if err := finish(nil); err != nil {
			t.Fatal(err)
		}
		checkAnswerFile(t, o.output, "last")
	}
}

func TestFailedRunPreservesAnswerFile(t *testing.T) {
	o := options{output: filepath.Join(t.TempDir(), "answer")}
	if err := os.WriteFile(o.output, []byte("prior"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, finish := o.outputFor(&out, "session", noWarning)
	renderEvents(t, r, core.TextDelta{Text: "partial"}, core.RunEnded{Status: core.RunStatusCanceled})
	if err := finish(errInterrupted); !errors.Is(err, errInterrupted) {
		t.Fatal(err)
	}
	checkAnswerFile(t, o.output, "prior")
}

func TestReceiptReportsFileFailure(t *testing.T) {
	var out bytes.Buffer
	o := options{format: "json", output: t.TempDir()}
	r, finish := o.outputFor(&out, "session", noWarning)
	renderEvents(t, r, core.TextDelta{Text: "done"}, core.RunEnded{Status: core.RunStatusCompleted})
	err := finish(nil)
	if err == nil {
		t.Fatal("replaced a directory")
	}
	var got receipt
	if decode := json.Unmarshal(out.Bytes(), &got); decode != nil || got.Status != core.RunStatusFailed || got.Answer != "done" || got.Error != err.Error() {
		t.Fatalf("receipt %s, error %v", out.String(), err)
	}
}

func TestReceiptDistinguishesTimeoutFromInterruption(t *testing.T) {
	var out bytes.Buffer
	o := options{format: "json"}
	_, finish := o.outputFor(&out, "session", noWarning)
	err := finish(context.DeadlineExceeded)
	var got receipt
	if !errors.Is(err, context.DeadlineExceeded) || json.Unmarshal(out.Bytes(), &got) != nil || got.Status != core.RunStatusDeadlineExceeded {
		t.Fatalf("timeout receipt: %s (%v)", &out, err)
	}
}

func TestInterruptKeepsItsCauseWhenCleanupTimesOut(t *testing.T) {
	var out bytes.Buffer
	_, finish := (&options{format: "json"}).outputFor(&out, "id", noWarning)
	err := finish(errors.Join(errInterrupted, context.DeadlineExceeded))
	var got receipt
	if exitCode(err) != exitInterrupted || json.Unmarshal(out.Bytes(), &got) != nil || got.Status != core.RunStatusCanceled {
		t.Fatalf("interrupt receipt: %s (exit %d)", &out, exitCode(err))
	}
}

// An answer file keeps the link by which it is reached and the mode it has.
func TestWriteAnswerFollowsALink(t *testing.T) {
	kept, path := filepath.Join(t.TempDir(), "kept"), filepath.Join(t.TempDir(), "answer")
	if err := os.WriteFile(kept, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(kept, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(kept, path); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	if err := writeAnswer(path, "new"); err != nil {
		t.Fatal(err)
	}
	checkAnswerFile(t, kept, "new")
	if to, err := os.Readlink(path); err != nil || to != kept {
		t.Errorf("the answer file leads to %q, %v", to, err)
	}
	if info, err := os.Stat(kept); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("the answer file has the mode %v, %v", info.Mode(), err)
	}
}
