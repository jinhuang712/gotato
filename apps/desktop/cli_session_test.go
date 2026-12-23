package desktop_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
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
	"github.com/jinhuang712/gotato/models"
)

// The CLI opens a Session in Desktop. The person continues in the window,
// steers that Run from the terminal and resumes the same Session there.
func TestCLIAndDesktopShareASession(t *testing.T) {
	d := newCLIDay(t, newDesk(t))

	first := d.runFromCLI("Read the note", "The note is ready.", "--desktop", "-C", d.workspace)
	id := first.SessionID
	d.say("Summarize it", 0, ui.KeyEnter)
	call := d.asked()
	call.wantHolds(t, "The note is ready.", "Summarize it")
	withdrawn := d.steer(id, "In German")
	d.until("Queued")
	var back contract.Withdrawn
	d.startCLI("session", "withdraw", id, withdrawn)(&back)
	if back.Text != "In German" {
		t.Fatalf("withdraw returned %+v", back)
	}
	d.untilGone("Queued")
	sent := d.steer(id, "In French")
	d.until("Queued")
	call.reply <- testkit.Text("Here is the summary.")
	steered := d.asked()
	if got := testkit.UserText(steered.ModelRequest); got != "Read the note\nSummarize it\nIn French\n" {
		t.Fatalf("user messages after steering: %q", got)
	}
	steered.reply <- testkit.Text("Bonjour.")
	d.until("In French", "Bonjour.")
	d.over()

	last := d.runFromCLI("Translate it", "It means hello.", "-r", id)
	d.checkSharedRuns(first, last, sent)
	if !slices.Equal(d.desktopOpens, []string{id}) {
		t.Fatalf("Desktop open requests %v, want %s once", d.desktopOpens, id)
	}
	sessions, err := d.client.Sessions(t.Context())
	if err != nil || len(sessions) != 1 || sessions[0].ID != id {
		t.Fatalf("the Daemon lists %+v (%v), want only %q", sessions, err, id)
	}
}

func TestCLIResumesADesktopSession(t *testing.T) {
	files := newDesk(t)
	workspace := files.workspace
	files.workspace = filepath.Join(files.data, "workspace-link")
	if err := os.Symlink(workspace, files.workspace); err != nil {
		t.Fatal(err)
	}
	d := newCLIDay(t, files)
	const title = "Read the note"
	d.say(title, 0, ui.KeyEnter)
	d.asked().reply <- testkit.Text("The desktop reply.")
	d.until("The desktop reply.")
	session := listed(t, d.client, title, func(s contract.SessionInfo) bool { return !s.Running && s.Last != nil })
	id := d.findPastADecoy(session, workspace, title)

	before := d.settled(id)
	if runs := before.runs(); len(runs) != 1 {
		t.Fatalf("Desktop started %d Runs, want one", len(runs))
	}
	d.refuseIdleInterrupt(id, before)

	d.app.NewConversation()
	d.tt.Frame()
	const resumedPrompt = "Read the next note"
	receipt := d.runFromCLI(resumedPrompt, "The resumed reply.", "--resume", id, "--desktop")
	if receipt.SessionID != id || !slices.Equal(d.desktopOpens, []string{id}) {
		t.Fatalf("resume returned %+v and opened %v, want %s once", receipt, d.desktopOpens, id)
	}
	d.until("The desktop reply.")
	afterResume := d.settled(id)
	if want := append(before.runs(), receipt.Runs[0].ID); !slices.Equal(afterResume.runs(), want) {
		t.Fatalf("Runs after resume %v, want %v", afterResume.runs(), want)
	}

	d.app.NewConversation()
	d.tt.Frame()
	d.untilGone(resumedPrompt)
	var opened cliReceipt
	d.startCLI("session", "open", id)(&opened)
	d.until(resumedPrompt, "The resumed reply.")
	if opened.SessionID != id || !slices.Equal(d.desktopOpens, []string{id, id}) {
		t.Fatalf("session open returned %+v and opened %v", opened, d.desktopOpens)
	}
	if afterOpen := d.history(id); afterOpen.Head != afterResume.Head {
		t.Fatalf("session open advanced the event head from %d to %d", afterResume.Head, afterOpen.Head)
	}
	var all contract.SessionList
	d.startCLI("session", "list")(&all)
	if len(all.Sessions) != 2 {
		t.Fatalf("resume and open left %d sessions, want Desktop session and decoy", len(all.Sessions))
	}
}

type cliDay struct {
	*day

	desktopOpens []string
}

func newCLIDay(t *testing.T, files desk) *cliDay {
	t.Helper()
	d := &day{desk: files, model: make(playedModel)}
	// Use the short temporary socket directory as HOME for CLI discovery.
	t.Setenv("HOME", d.run)
	t.Chdir(d.workspace)
	d.run = local.DirsOf(d.run).Run
	c, stop := serveDaemon(t, d.desk, local.Config{
		DataDir: d.data, GlobalDir: configure(t, d.desk, "ANTHROPIC_API_KEY=test-key\n"),
		Version: daemon.ExecutableVersion(), NewModel: d.model.build,
	})
	t.Cleanup(stop)
	d.client = c
	d.view = openWindow(t, c, d.desk)
	t.Cleanup(d.app.Close)
	d.until("Haiku 5.5")
	return &cliDay{day: d}
}

func (d *cliDay) command() cli.Command {
	return cli.Command{OpenDesktop: func(id string) error {
		d.desktopOpens = append(d.desktopOpens, id)
		d.posts <- func() { d.app.OpenSession(id) }
		return nil
	}}
}

// findPastADecoy gives another Session the title of session, then searches the
// directory by that title from the terminal and returns the ID it finds.
func (d *cliDay) findPastADecoy(session contract.SessionInfo, dir, title string) string {
	d.t.Helper()
	ctx := d.t.Context()
	decoy, err := d.client.NewSession(ctx, contract.NewSession{Workspace: d.t.TempDir()})
	if err != nil {
		d.t.Fatal(err)
	}
	if err := d.client.Rename(ctx, decoy.ID, session.Title); err != nil {
		d.t.Fatal(err)
	}
	var found contract.SessionList
	d.startCLI("session", "list", "--dir", dir, "--search", title, "--limit", "1")(&found)
	if len(found.Sessions) != 1 || found.Sessions[0].ID != session.ID {
		d.t.Fatalf("directory search returned %+v, want Desktop session %s", found.Sessions, session.ID)
	}
	return found.Sessions[0].ID
}

// refuseIdleInterrupt interrupts a Session that runs nothing, which is refused
// and leaves the history as it was before.
func (d *cliDay) refuseIdleInterrupt(id string, before cliHistory) {
	d.t.Helper()
	var out, notes bytes.Buffer
	cmd := d.command()
	code := cmd.Execute([]string{"--json-errors", "session", "message", id, "--kind", "interrupt", "Read faster"}, strings.NewReader(""), &out, &notes)
	var failure struct{ Code string }
	if err := json.Unmarshal(notes.Bytes(), &failure); err != nil || code != 1 || failure.Code != string(models.CodeInvalidState) || out.Len() != 0 {
		d.t.Fatalf("idle interrupt exited %d, stdout %q, stderr %q", code, out.String(), notes.String())
	}
	if after := d.history(id); after.Head != before.Head {
		d.t.Fatalf("idle interrupt advanced the event head from %d to %d", before.Head, after.Head)
	}
}

// startCLI leaves the window free to process Events while the terminal
// follows a Run. The returned function waits for the command's JSON output.
func (d *cliDay) startCLI(args ...string) func(any) {
	cmd := d.command()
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

func (d *cliDay) steer(id, text string) string {
	d.t.Helper()
	var sent contract.Sent
	d.startCLI("session", "message", id, "--kind", "steer", text)(&sent)
	if !sent.Queued || sent.MessageID == "" {
		d.t.Fatalf("the CLI did not queue %q for the window's Run: %+v", text, sent)
	}
	return sent.MessageID
}

type cliReceipt struct {
	SessionID string `json:"session_id"`
	Answer    string `json:"answer"`
	Runs      []struct {
		ID string `json:"run_id"`
	} `json:"runs"`
}

// runFromCLI holds the reply until the window shows the Run in progress.
func (d *cliDay) runFromCLI(prompt, answer string, flags ...string) cliReceipt {
	d.t.Helper()
	args := append([]string{"--format", "json", "--timeout", e2eWait.String()}, flags...)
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

type cliHistory struct {
	Head   uint64 `json:"head"`
	Events []struct {
		Kind    string `json:"kind"`
		Run     string `json:"run_id"`
		Message string `json:"message_id"`
	} `json:"events"`
}

func (d *cliDay) history(id string) cliHistory {
	d.t.Helper()
	var page cliHistory
	d.startCLI("session", "events", id)(&page)
	return page
}

// settled is the history once the Session is released, which is written a
// moment after its Run ended.
func (d *cliDay) settled(id string) cliHistory {
	d.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		page := d.history(id)
		if n := len(page.Events); n > 0 && page.Events[n-1].Kind == "session_released" {
			return page
		}
		if time.Now().After(deadline) {
			d.t.Fatalf("Session %s was not released: %+v", id, page.Events)
		}
	}
}

func (h cliHistory) runs() []string {
	var runs []string
	for _, event := range h.Events {
		if event.Kind == "run_started" {
			runs = append(runs, event.Run)
		}
	}
	return runs
}

// The stored history must have one Run per prompt. The CLI's steer belongs
// to the Run in between the two it started.
func (d *cliDay) checkSharedRuns(first, last cliReceipt, message string) {
	d.t.Helper()
	page := d.history(first.SessionID)
	var steered string
	for _, e := range page.Events {
		if e.Kind == "message_queued" && e.Message == message {
			steered = e.Run
		}
	}
	want := []string{first.Runs[0].ID, steered, last.Runs[0].ID}
	if runs := page.runs(); last.SessionID != first.SessionID || steered == "" || !slices.Equal(runs, want) {
		d.t.Fatalf("Runs %q, steer in %q, CLI receipts %+v and %+v", runs, steered, first, last)
	}
}
