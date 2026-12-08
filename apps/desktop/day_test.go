package desktop_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// The scenarios of a day that no real model can be made to play at the right
// moment. The test plays the model: the window, the Daemon and the tools are
// the real ones.

// modelCall is one request of the Daemon that waits for the test's reply.
type modelCall struct {
	models.ModelRequest
	model, effort string
	reply         chan testkit.Script
}

// playedModel hands every request to the test and returns what it replies.
type playedModel chan modelCall

// build returns the model of one model ID and effort, as the Daemon asks.
func (p playedModel) build(model, effort string) (models.Model, error) {
	return testkit.NewFuncModel(func(ctx context.Context, r models.ModelRequest) (testkit.Script, error) {
		call := modelCall{r, model, effort, make(chan testkit.Script, 1)}
		select {
		case p <- call:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		select {
		case script := <-call.reply:
			return script, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}), nil
}

// day is a window on a Daemon whose model the test plays.
type day struct {
	*view
	desk
	model  playedModel
	client *client.Client
}

// newDay starts the Daemon and opens the window, with a model to pick.
func newDay(t *testing.T) (*day, func() *view) {
	t.Helper()
	d := &day{desk: newDesk(t), model: make(playedModel)}
	c, stop := serveDaemon(t, d.desk, local.Config{
		DataDir: d.data, GlobalDir: configure(t, d.desk, "ANTHROPIC_API_KEY=test-key\n"), Version: "test", NewModel: d.model.build,
	})
	t.Cleanup(stop)
	d.client = c
	again := func() *view {
		v := openWindow(t, c, d.desk)
		v.until("Haiku 5.5")
		return v
	}
	d.view = again()
	return d, again
}

// say types text into the composer and sends it with a key.
func (d *day) say(text string, mods ui.Modifiers, key ui.Key) {
	d.tt.Type(text)
	d.tt.Key(mods, key)
	d.tt.Frame()
}

// under clicks the button label of the bar under the message that shows text.
func (d *day) under(text, label string) {
	d.t.Helper()
	at, ok := d.tt.Find(text)
	if !ok {
		d.t.Fatalf("the window shows no %q", text)
	}
	for _, info := range d.tt.AccessAll() {
		if info.Name == label && info.Bounds.Y >= at.Y+at.H {
			d.tt.ClickAt(info.Bounds.Center())
			d.tt.Frame()
			return
		}
	}
	d.t.Fatalf("no %q under %q", label, text)
}

// opened waits until the conversation titled title is the open one: the list
// names it, and the header too.
func (d *day) opened(title string) {
	d.t.Helper()
	timeout := time.After(e2eWait)
	for {
		named := 0
		for _, text := range d.tt.Texts() {
			if text == title {
				named++
			}
		}
		if named > 1 {
			return
		}
		select {
		case fn := <-d.posts:
			fn()
			d.tt.Frame()
		case <-timeout:
			d.t.Fatalf("%q did not open; the window shows %q", title, d.tt.Texts())
		}
	}
}

// deletes deletes the conversation titled title once its Run has ended.
func (d *day) deletes(title string) {
	d.t.Helper()
	for deadline := time.Now().Add(e2eWait); time.Now().Before(deadline); time.Sleep(e2eIdle) {
		sessions, err := d.client.Sessions(d.t.Context())
		if err != nil {
			d.t.Fatal(err)
		}
		at := slices.IndexFunc(sessions, func(s contract.SessionInfo) bool { return s.Title == title && !s.Running })
		if at < 0 {
			continue
		}
		if err := d.client.Delete(d.t.Context(), sessions[at].ID); err != nil {
			d.t.Fatal(err)
		}
		return
	}
	d.t.Fatalf("no conversation %q whose Run ended", title)
}

// asked is the next request to the model, while the window goes on.
func (d *day) asked() modelCall {
	d.t.Helper()
	timeout := time.After(e2eWait)
	for {
		select {
		case call := <-d.model:
			return call
		case fn := <-d.posts:
			fn()
			d.tt.Frame()
		case <-timeout:
			d.t.Fatalf("the model was not asked; the window shows %q", d.tt.Texts())
		}
	}
}

// over waits until the Run of the open conversation is over in the window.
func (d *day) over() {
	d.t.Helper()
	timeout := time.After(e2eWait)
	for slices.Contains(d.tt.Texts(), "Stop") {
		select {
		case fn := <-d.posts:
			fn()
			d.tt.Frame()
		case <-timeout:
			d.t.Fatalf("the Run never ended; the window shows %q", d.tt.Texts())
		}
	}
}

// file waits until a command wrote the file name in the workspace.
func (d *day) file(name string) {
	d.t.Helper()
	for deadline := time.Now().Add(e2eWait); time.Now().Before(deadline); time.Sleep(e2eIdle) {
		if _, err := os.Stat(filepath.Join(d.workspace, name)); err == nil {
			return
		}
	}
	d.t.Fatalf("no command wrote %s", name)
}

// write writes a file of the workspace.
func (d *day) write(name, text string) {
	d.t.Helper()
	path := filepath.Join(d.workspace, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		d.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		d.t.Fatal(err)
	}
}

// runs replies with one shell command.
func (c modelCall) runs(t *testing.T, id, command string) {
	t.Helper()
	c.reply <- testkit.ToolCalls(toolCall(t, id, contract.ToolBash, contract.BashArgs{Command: command}))
}

// holds reports whether any text the model is sent holds want.
func (c modelCall) holds(want string) bool {
	return strings.Contains(c.SystemInstructions, want) || slices.ContainsFunc(c.Messages, func(m models.Message) bool {
		return strings.Contains(models.TextOf(m), want) || (m.ToolResult != nil && strings.Contains(m.ToolResult.SafeError, want))
	})
}

// wantHolds fails the test unless the model is sent each of wants.
func (c modelCall) wantHolds(t *testing.T, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !c.holds(want) {
			t.Errorf("the model is not sent %q", want)
		}
	}
}

// A person adds a fact while a command runs, queues what comes after the task,
// cuts a reply short with a correction, and stops a command. Each reaches the
// model when the window says it will, and the model reads what the stopped
// command had printed.
func TestAPersonChangesTheCourseOfARun(t *testing.T) {
	d, _ := newDay(t)
	d.say("Run the checks", 0, ui.KeyEnter)
	d.asked().runs(t, "c1", "touch started; until [ -e go ]; do sleep 0.02; done; echo passed")
	d.file("started")

	d.say("also the README", 0, ui.KeyEnter)
	d.say("then the changelog", ui.Cmd, ui.KeyEnter)
	d.until("Queued", "also the README", "then the changelog", "when the task ends")
	d.write("go", "")
	steered := d.asked()
	steered.wantHolds(t, "passed", "also the README")
	if steered.holds("then the changelog") {
		t.Error("the message for after the task reached the model during it")
	}

	d.say("with tabs", ui.Alt, ui.KeyPeriod)
	interrupted := d.asked()
	interrupted.wantHolds(t, "with tabs")
	if interrupted.holds("then the changelog") {
		t.Error("the message for after the task reached the model with the interrupt")
	}
	interrupted.reply <- testkit.Text("The README has tabs.")

	after := d.asked()
	after.wantHolds(t, "The README has tabs.", "then the changelog")
	after.runs(t, "c2", "echo half of it; touch half; sleep 60")
	d.file("half")
	d.tt.Key(0, ui.KeyEscape)
	d.until("The README has tabs.", "Stopped")
	d.over()

	d.say("go on", 0, ui.KeyEnter)
	next := d.asked()
	next.wantHolds(t, "half of it", "go on")
	next.reply <- testkit.Text("Going on from the half.")
	d.until("Going on from the half.")
}

// Two tasks go side by side, a conversation each. The window closes while the
// first still goes, and a window opened later shows how it ended.
func TestTasksGoOnSideBySideAndWithoutAWindow(t *testing.T) {
	d, again := newDay(t)
	d.say("Sort the photos", 0, ui.KeyEnter)
	photos := d.asked()
	d.app.NewConversation()
	d.say("Draft the letter", 0, ui.KeyEnter)
	letter := d.asked()
	if letter.holds("Sort the photos") {
		t.Error("the second conversation is sent the first one's message")
	}
	letter.reply <- testkit.Text("The letter is drafted.")
	d.until("The letter is drafted.", "Sort the photos")
	d.app.Close()

	photos.reply <- testkit.Text("The photos are sorted.")
	d.view = again()
	d.until("Sort the photos", "Draft the letter")
	d.click("Sort the photos")
	d.until("The photos are sorted.")
}

// What the person changes between two messages counts at the next one: a rule
// they wrote, a skill they installed, and the effort they picked.
func TestAChangeBetweenTwoMessagesCountsAtTheNext(t *testing.T) {
	d, _ := newDay(t)
	d.say("Hello", 0, ui.KeyEnter)
	first := d.asked()
	if first.holds("Answer in Danish.") || first.holds("tidy-desk") {
		t.Fatal("the model knows the rule and the skill before they are written")
	}
	first.reply <- testkit.Text("Hello to you.")
	d.until("Hello to you.")
	d.over()

	d.write("AGENTS.md", "Answer in Danish.\n")
	d.write(".gotato/skills/tidy-desk/SKILL.md", "---\nname: tidy-desk\ndescription: Tidies a desk.\n---\nPut things away.\n")
	d.click("Claude Haiku 5.5")
	d.click("Low")
	// The panel stays open after an effort is picked, and Escape closes it.
	d.tt.Key(0, ui.KeyEscape)
	d.tt.Advance(e2eSettle)
	d.say("Hello again", 0, ui.KeyEnter)
	second := d.asked()
	second.wantHolds(t, "Answer in Danish.", "tidy-desk", "Hello to you.")
	if first.effort != "xhigh" || second.effort != "low" {
		t.Errorf("the efforts are %q and %q, want xhigh and then low", first.effort, second.effort)
	}
	second.reply <- testkit.Text("Hej igen.")
	d.until("Hej igen.")
}

// A person rewords their first message after a command ran for it. The model
// is sent the new words with nothing of the first try, and that what the
// command changed stayed; the window shows the new way alone.
func TestAPersonRewordsAnEarlierMessage(t *testing.T) {
	d, again := newDay(t)
	d.say("Sort the photos by name", 0, ui.KeyEnter)
	d.asked().runs(t, "c1", "touch sorted")
	d.asked().reply <- testkit.Text("They are sorted by name.")
	d.until("They are sorted by name.")
	d.over()

	d.click("Edit")
	d.tt.Key(ui.Cmd, ui.KeyA)
	d.say("Sort the photos by date", 0, ui.KeyEnter)
	second := d.asked()
	second.wantHolds(t, "Sort the photos by date", "were not changed back")
	if second.holds("by name") {
		t.Error("the model is sent the first try")
	}
	second.reply <- testkit.Text("They are sorted by date.")
	for _, v := range []*view{d.view, again()} {
		if v != d.view {
			v.until("Sort the photos by date")
			v.click("Sort the photos by date")
		}
		v.until("They are sorted by date.")
		if v.shows("They are sorted by name.") {
			t.Errorf("the window shows the first try: %q", v.tt.Texts())
		}
	}
}

// A person forks a conversation at their second message while the model works
// on it. The fork holds what came before, its model is told that what the
// command changed stayed, and each conversation goes on alone, also once the
// first is deleted and the window opened again.
func TestAPersonForksAConversation(t *testing.T) {
	d, again := newDay(t)
	d.say("Sort the photos", 0, ui.KeyEnter)
	d.asked().reply <- testkit.Text("They are sorted by name.")
	d.until("They are sorted by name.")
	d.over()
	d.say("Split them by month", 0, ui.KeyEnter)
	d.asked().runs(t, "c1", "touch split")
	first := d.asked()

	d.under("Split them by month", "Fork from here")
	d.opened("Sort the photos (fork)")
	d.tt.Key(ui.Cmd, ui.KeyA)
	d.say("Split them by place", 0, ui.KeyEnter)
	second := d.asked()
	second.wantHolds(t, "They are sorted by name.", "Split them by place", "were not changed back")
	if second.holds("by month") {
		t.Error("the fork's model is sent the message the fork was made at")
	}
	second.reply <- testkit.Text("One folder for each place.")
	d.until("One folder for each place.")
	first.reply <- testkit.Text("One folder for each month.")

	d.deletes("Sort the photos")
	v := again()
	v.until("Sort the photos (fork)")
	v.click("Sort the photos (fork)")
	v.until("They are sorted by name.", "Split them by place", "One folder for each place.")
	if v.shows("by month") {
		t.Errorf("the fork shows the other way: %q", v.tt.Texts())
	}
}
