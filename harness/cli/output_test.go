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

func TestReceiptAfterFailedSecondRun(t *testing.T) {
	var out bytes.Buffer
	o := options{format: "json", temporary: true, output: filepath.Join(t.TempDir(), "answer")}
	r, finish := o.outputFor(&out, "session")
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
	for _, o := range []options{{json: true}, {format: "jsonl"}} {
		var out, want bytes.Buffer
		o.output = filepath.Join(t.TempDir(), "answer")
		r, finish := o.outputFor(&out, "session")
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
	r, finish := o.outputFor(&out, "session")
	renderEvents(t, r, core.TextDelta{Text: "partial"}, core.RunEnded{Status: core.RunStatusCanceled})
	if err := finish(errInterrupted); !errors.Is(err, errInterrupted) {
		t.Fatal(err)
	}
	checkAnswerFile(t, o.output, "prior")
}

func TestReceiptReportsFileFailure(t *testing.T) {
	var out bytes.Buffer
	o := options{format: "json", output: t.TempDir()}
	r, finish := o.outputFor(&out, "session")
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
	_, finish := o.outputFor(&out, "session")
	err := finish(context.DeadlineExceeded)
	var got receipt
	if !errors.Is(err, context.DeadlineExceeded) || json.Unmarshal(out.Bytes(), &got) != nil || got.Status != core.RunStatusDeadlineExceeded {
		t.Fatalf("timeout receipt: %s (%v)", &out, err)
	}
}

func TestInterruptKeepsItsCauseWhenCleanupTimesOut(t *testing.T) {
	var out bytes.Buffer
	_, finish := (options{format: "json"}).outputFor(&out, "id")
	err := finish(errors.Join(errInterrupted, context.DeadlineExceeded))
	var got receipt
	if exitCode(err) != exitInterrupted || json.Unmarshal(out.Bytes(), &got) != nil || got.Status != core.RunStatusCanceled {
		t.Fatalf("interrupt receipt: %s (exit %d)", &out, exitCode(err))
	}
}

// An answer written to a link changes the file it leads to, which keeps its
// mode, and the link stays.
func TestWriteAnswerFollowsALink(t *testing.T) {
	dir := t.TempDir()
	target, link := filepath.Join(dir, "answer.txt"), filepath.Join(dir, "link.txt")
	if err := os.WriteFile(target, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	if err := writeAnswer(link, "new"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "new" {
		t.Errorf("the target holds %q, %v", got, err)
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is %v, %v", info, err)
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("the target is %v, %v, want its mode kept", info, err)
	}
}
