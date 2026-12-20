package desktop_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/cli"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/daemon"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// The CLI opens a Session in Desktop. The person continues in the window,
// steers that Run from the terminal and resumes the same Session there.
func TestCLIAndDesktopShareASession(t *testing.T) {
	d := &day{desk: newDesk(t), model: make(playedModel)}
	// Use the short temporary socket directory as HOME for CLI discovery.
	t.Setenv("HOME", d.run)
	t.Setenv("GOTATO_SIGN_IN", "")
	t.Chdir(d.workspace)
	d.run = local.DirsOf(d.run).Run
	c, stop := serveDaemon(t, d.desk, local.Config{
		DataDir: d.data, GlobalDir: configure(t, d.desk, "ANTHROPIC_API_KEY=test-key\n"),
		Version: daemon.ExecutableVersion(), NewModel: d.model.build,
	})
	defer stop()
	d.view = openWindow(t, c, d.desk)
	defer d.app.Close()
	d.until("Haiku 5.5")

	first := d.runFromCLI("Read the note", "The note is ready.", "--desktop", "-C", d.workspace)
	id := first.SessionID
	d.say("Summarize it", 0, ui.KeyEnter)
	call := d.asked()
	call.wantHolds(t, "The note is ready.", "Summarize it")
	var sent contract.Sent
	message := d.startCLI("session", "message", id, "--kind", "steer", "In French")
	message(&sent)
	if !sent.Queued || sent.MessageID == "" {
		t.Fatalf("the CLI did not steer the window's Run: %+v", sent)
	}
	d.until("Queued")
	call.reply <- testkit.Text("Here is the summary.")
	steered := d.asked()
	if got := testkit.UserText(steered.ModelRequest); got != "Read the note\nSummarize it\nIn French\n" {
		t.Fatalf("user messages after steering: %q", got)
	}
	steered.reply <- testkit.Text("Bonjour.")
	d.until("In French", "Bonjour.")
	d.over()

	last := d.runFromCLI("Translate it", "It means hello.", "--session", id)
	d.checkSharedRuns(first, last, sent.MessageID)
	sessions, err := c.Sessions(t.Context())
	if err != nil || len(sessions) != 1 || sessions[0].ID != id {
		t.Fatalf("the Daemon lists %+v (%v), want only %q", sessions, err, id)
	}
}

// startCLI leaves the window free to process Events while the terminal
// follows a Run. The returned function waits for the command's JSON output.
func (d *day) startCLI(args ...string) func(any) {
	cmd := cli.Command{OpenDesktop: func(id string) error {
		d.posts <- func() { d.app.OpenSession(id) }
		return nil
	}}
	var out, notes bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- cmd.Execute(args, strings.NewReader(""), &out, &notes)
	}()
	return func(result any) {
		d.t.Helper()
		select {
		case code := <-done:
			if code != 0 {
				d.t.Fatalf("gotato %v exited %d: %s", args, code, notes.String())
			}
		// [LIVENESS] A command waiting on a missing Event must not hang the test.
		case <-time.After(e2eWait):
			d.t.Fatalf("gotato %v did not finish", args)
		}
		if err := json.Unmarshal(out.Bytes(), result); err != nil {
			d.t.Fatalf("gotato %v wrote %q: %v", args, out.String(), err)
		}
	}
}

type cliReceipt struct {
	SessionID string `json:"session_id"`
	Answer    string `json:"answer"`
	Runs      []struct {
		ID string `json:"run_id"`
	} `json:"runs"`
}

// runFromCLI holds the reply until the window shows the Run in progress.
func (d *day) runFromCLI(prompt, answer string, flags ...string) cliReceipt {
	d.t.Helper()
	args := append([]string{"run", "--format", "json", "--timeout", e2eWait.String()}, flags...)
	finish := d.startCLI(append(args, prompt)...)
	call := d.asked()
	d.until(prompt, "Stop")
	call.reply <- testkit.Text(answer)
	var result cliReceipt
	finish(&result)
	if result.Answer != answer || result.SessionID == "" || len(result.Runs) != 1 {
		d.t.Fatalf("CLI result for %q: %+v", prompt, result)
	}
	d.until(answer)
	d.over()
	return result
}

// The stored history must have one Run per prompt. The CLI's steer belongs
// to the Run in between the two it started.
func (d *day) checkSharedRuns(first, last cliReceipt, message string) {
	d.t.Helper()
	var page struct {
		Events []struct {
			Kind    string `json:"kind"`
			Run     string `json:"run_id"`
			Message string `json:"message_id"`
		} `json:"events"`
	}
	events := d.startCLI("session", "events", first.SessionID)
	events(&page)
	var runs []string
	var steered string
	for _, e := range page.Events {
		if e.Kind == "run_started" {
			runs = append(runs, e.Run)
		}
		if e.Kind == "message_queued" && e.Message == message {
			steered = e.Run
		}
	}
	want := []string{first.Runs[0].ID, steered, last.Runs[0].ID}
	if last.SessionID != first.SessionID || steered == "" || !slices.Equal(runs, want) {
		d.t.Fatalf("Runs %q, steer in %q, CLI receipts %+v and %+v", runs, steered, first, last)
	}
}
