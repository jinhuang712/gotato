package window

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// The first message of a new conversation creates its Session in the folder
// the composer names and starts a Run with the model the composer shows.
func TestEnterStartsARunInANewConversation(t *testing.T) {
	r := newRig(t)
	// A folder here would make the Daemon search it for project instructions on launch.
	if got := r.app.catalog.Peek().Workspace; got != "" {
		t.Errorf("the initial catalog was requested for %q, want no folder", got)
	}
	r.say("hello", 0)
	r.until("the prompt reaches the Daemon", func() bool {
		return r.daemon.count(func() int { return len(r.daemon.prompts) }) == 1 && r.app.convs.selected.Peek() != ""
	})
	if got := r.daemon.created[0].Workspace; got != "" {
		t.Errorf("the Session was created in %q", got)
	}
	if got := r.daemon.prompts[0]; got.Text != "hello" || got.Model != "model-a" || got.Effort != "high" {
		t.Errorf("the prompt was %+v", got)
	}
	if r.app.draft.Peek() != "" {
		t.Errorf("the composer still holds %q", r.app.draft.Peek())
	}
	if r.app.convs.selected.Peek() != "s1" {
		t.Errorf("the new conversation is not open: %q", r.app.convs.selected.Peek())
	}
}

// Enter picks a candidate while an input method composes, and sends nothing.
func TestEnterWhileComposingSendsNothing(t *testing.T) {
	r := newRig(t)
	r.tt.Compose("ni", 2)
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if n := r.daemon.count(func() int { return len(r.daemon.prompts) + len(r.daemon.created) }); n != 0 {
		t.Fatalf("composed input was sent: %d calls", n)
	}
}

// Shift+Enter breaks the line and sends nothing.
func TestShiftEnterBreaksTheLine(t *testing.T) {
	r := newRig(t)
	r.tt.Type("one")
	r.tt.Key(ui.Shift, ui.KeyEnter)
	r.tt.Type("two")
	r.tt.Frame()
	if r.app.draft.Peek() != "one\ntwo" {
		t.Errorf("the composer holds %q", r.app.draft.Peek())
	}
	if n := r.daemon.count(func() int { return len(r.daemon.created) }); n != 0 {
		t.Error("a line break sent a message")
	}
}

// While a Run goes, Option+period sends the composer's text as an Interrupt,
// and nothing when there is none.
func TestOptionPeriodInterrupts(t *testing.T) {
	r := newRig(t)
	r.running()
	r.tt.Key(ui.Alt, ui.KeyPeriod)
	r.tt.Type("with tabs")
	r.tt.Key(ui.Alt, ui.KeyPeriod)
	r.until("the interrupt is sent", func() bool { return r.daemon.count(func() int { return len(r.daemon.messages) }) == 1 })
	if m := r.daemon.messages[0]; m.Kind != contract.MessageInterrupt || m.Text != "with tabs" || r.app.draft.Peek() != "" {
		t.Errorf("sent %+v, and the composer holds %q", m, r.app.draft.Peek())
	}
}

// While a Run goes, Enter queues a Steer and Command+Enter a FollowUp, and
// neither starts a Run.
func TestAMessageDuringARunIsQueued(t *testing.T) {
	r := newRig(t)
	r.running()
	r.say("also the README", 0)
	r.say("then the changelog", ui.Cmd)
	r.until("both messages reach the Daemon", func() bool {
		return r.daemon.count(func() int { return len(r.daemon.messages) }) == 2
	})
	kinds := []string{r.daemon.messages[0].Kind, r.daemon.messages[1].Kind}
	if kinds[0] != contract.MessageSteer || kinds[1] != contract.MessageFollowUp {
		t.Errorf("the messages were queued as %v", kinds)
	}
	if n := len(r.daemon.prompts); n != 0 {
		t.Errorf("a message during a Run started %d Runs", n)
	}
}

// Messages queued one right after another reach the Daemon in the order the
// person sent them, however long the Daemon takes for each.
func TestQueuedMessagesKeepTheirOrder(t *testing.T) {
	r := newRig(t)
	r.running()
	var want []string
	for i := range 20 {
		want = append(want, fmt.Sprint("message ", i))
		r.say(want[i], 0)
	}
	r.until("every message reaches the Daemon", func() bool {
		return r.daemon.count(func() int { return len(r.daemon.messages) }) == len(want)
	})
	var got []string
	for _, m := range r.daemon.messages {
		got = append(got, m.Text)
	}
	if !slices.Equal(got, want) {
		t.Errorf("the Daemon took %q", got)
	}
}

// Escape stops the Run in flight.
func TestEscapeStopsTheRun(t *testing.T) {
	r := newRig(t)
	r.running()
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	r.until("the stop reaches the Daemon", func() bool { return r.daemon.count(func() int { return r.daemon.aborts }) == 1 })
}

// One stop of a Run is one request: while the Run is stopping, a further
// press asks the Daemon for nothing, and the next Run can be stopped again.
func TestASecondStopOfARunAsksNothing(t *testing.T) {
	r := newRig(t)
	cv := r.running()
	aborts := func() int { return r.daemon.count(func() int { return r.daemon.aborts }) }
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	r.until("the stop reaches the Daemon", func() bool { return aborts() == 1 })

	r.tt.Key(0, ui.KeyEscape)
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	// A request leaves the window in a goroutine: give a second one the time
	// to arrive before counting.
	time.Sleep(50 * time.Millisecond)
	if n := aborts(); n != 1 {
		t.Fatalf("3 presses during one Run asked the Daemon to stop %d times, want 1", n)
	}

	ended := core.NewHeader("s1", "run-1", 0)
	ended.Number = 2
	r.feed(core.RunEnded{Header: ended, Status: core.RunStatusCanceled})
	next := core.NewHeader("s1", "run-2", 0)
	next.Number = 3
	r.feed(core.RunStarted{Header: next})
	r.until("the next Run shows", func() bool { run := cv.live.Peek().Run(); return run.Running && run.ID == "run-2" })
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	r.until("the stop of the next Run reaches the Daemon", func() bool { return aborts() == 2 })
}

// A message the Daemon refuses goes back into the composer, with the reason
// over it.
func TestARefusedMessageReturnsToTheComposer(t *testing.T) {
	r := newRig(t)
	r.daemon.refuse = errRefused
	r.say("hello", 0)
	r.until("the refusal shows", func() bool { return r.shows(errRefused.Message) })
	if r.app.draft.Peek() != "hello" {
		t.Errorf("the composer holds %q", r.app.draft.Peek())
	}
}

// A refused message goes over what the person typed since, so neither is lost.
func TestARefusedMessageKeepsWhatIsTyped(t *testing.T) {
	r := newRig(t)
	r.running()
	r.tt.Type("the next one")
	r.app.sent("s1", contract.Prompt{Text: "refused"}, errRefused)
	r.tt.Frame()
	if got := r.app.draft.Peek(); got != "refused\n\nthe next one" {
		t.Errorf("the composer holds %q", got)
	}
}

// Messages sent before the window read that a Run goes are queued for it, each
// as the person sent it and in their order.
func TestMessagesBeforeARunShowsAreQueued(t *testing.T) {
	r := newRig(t)
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	r.daemon.busy = &client.Error{Code: string(models.CodeBusy), Message: "a Run goes"}
	r.say("also the README", 0)
	r.say("then the changelog", ui.Cmd)
	r.until("both are queued", func() bool { return r.daemon.count(func() int { return len(r.daemon.messages) }) == 2 })
	r.daemon.mu.Lock()
	got := slices.Clone(r.daemon.messages)
	r.daemon.mu.Unlock()
	if got[0].Text != "also the README" || got[0].Kind != contract.MessageSteer || got[1].Text != "then the changelog" || got[1].Kind != contract.MessageFollowUp {
		t.Errorf("the Daemon was sent %+v", got)
	}
	if r.shows("a Run goes") || r.app.draft.Peek() != "" {
		t.Errorf("the composer holds %q, and the window shows %q", r.app.draft.Peek(), r.tt.Texts())
	}
}

// With no API key the window says so, and still draws.
func TestNoKeyShowsABanner(t *testing.T) {
	r := newRig(t)
	r.app.catalog.learn(func(c contract.Catalog) contract.Catalog {
		c.KeySet = false
		return c
	})
	r.tt.Frame()
	if !r.shows("No API key") {
		t.Errorf("the window shows %q", r.tt.Texts())
	}
}

// The Events of a Run show in the window as they arrive: the person's
// message, the progress and the reply. The work folds to one line once the
// reply follows it, and a click unfolds its tool calls.
func TestARunShowsInTheWindow(t *testing.T) {
	r := newRig(t)
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	events := sampleEvents(t)
	for _, e := range events {
		r.daemon.events <- e
	}
	cv := r.app.convs.byID["s1"]
	r.until("the reply shows", func() bool { return !cv.live.Peek().Run().Running && r.shows("The window now only draws") })
	if r.shows("apps/desktop/window/chat.go") {
		t.Errorf("the work is not folded once the reply follows: %q", r.tt.Texts())
	}
	if err := r.tt.Click("Worked"); err != nil {
		t.Fatal(err)
	}
	r.tt.Advance(snapSettle)
	for _, want := range []string{"Split chat.go so the window only draws", "apps/desktop/window/chat.go", "+42 \u2212118", "Progress", "2 / 3", "The window now only draws"} {
		if !r.shows(want) {
			t.Errorf("the window does not show %q: %q", want, r.tt.Texts())
		}
	}
}

// The progress keeps its size when the Run settles, as clearing it is the
// Agent's own job, and only the person makes it smaller, from its menu.
func TestOnlyThePersonSizesTheProgress(t *testing.T) {
	r := newRigListing(t, sampleList)
	r.sampled()
	const step = "Move the state to session.go"
	if !r.shows(step) {
		t.Fatalf("the steps left as the Run settled: %q", r.tt.Texts())
	}
	if err := r.tt.RightClick("Progress card"); err != nil {
		t.Fatal(err)
	}
	r.pick("Composer tag")
	r.tt.Advance(snapSettle)
	if r.shows(step) {
		t.Errorf("the small card lists the steps: %q", r.tt.Texts())
	}
}

// A title the Daemon refuses goes back to the stored one, and the window says
// why. A later title that it takes stays.
func TestARefusedTitleGoesBack(t *testing.T) {
	r := newRigListing(t, []contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.daemon.mu.Lock()
	r.daemon.refuse = &client.Error{Code: "busy", Message: "the Session is busy"}
	r.daemon.mu.Unlock()
	rename := func(to string) {
		t.Helper()
		r.choose("A task", "Rename")
		r.tt.Key(ui.Cmd, ui.KeyA)
		r.tt.Type(to)
		r.tt.Key(0, ui.KeyEnter)
		r.tt.Frame()
	}
	rename("Login bug")
	r.until("the refusal shows", func() bool { return r.shows("The conversation could not be renamed") })
	r.until("the stored title is back", func() bool { return r.tt.HasExactText("A task") && !r.tt.HasExactText("Login bug") })
	r.daemon.mu.Lock()
	r.daemon.refuse = nil
	r.daemon.mu.Unlock()
	rename("Login page")
	r.until("the next title reaches the Daemon", func() bool { return r.daemon.count(func() int { return len(r.daemon.renamed) }) == 2 })
	if !r.tt.HasExactText("Login page") {
		t.Errorf("the row shows %q", r.tt.Texts())
	}
}

// The menu of a conversation's row deletes it at the Daemon, and the window
// goes back to a new conversation when it was the open one.
func TestTheRowMenuDeletesAConversation(t *testing.T) {
	r := newRig(t)
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	r.tt.Frame()
	if err := r.tt.RightClick("A task"); err != nil {
		t.Fatal(err)
	}
	r.pick("Delete")
	r.until("the conversation closes", func() bool { return r.app.convs.selected.Peek() == "" })
	if n := r.daemon.count(func() int { return r.daemon.deleted }); n != 1 {
		t.Errorf("the Daemon was asked to delete %d conversations", n)
	}
}

// Typing during a Run must never put Send under a pointer aimed at Stop.
func TestStopStaysPutWhileTyping(t *testing.T) {
	a, _ := sampleConversation(t, func(e core.Event) bool {
		_, started := e.(core.RunStarted)
		return started
	})
	a.cfg.PickFiles = func(string) []string { return nil }
	c := a.catalog.Peek()
	c.Models = []contract.ModelInfo{{ID: c.DefaultModel, Provider: "OpenCode Go", Name: "DeepSeek V4.1 Flash", Efforts: sampleEfforts}}
	a.catalog.hear(c)
	tt := ui.NewTester(a.View, rigWidth, rigHeight)
	for _, width := range []float32{rigWidth, 390, 320} {
		tt.Resize(width, rigHeight)
		settle(tt)
		stop := findIn(t, tt, "Stop")
		tt.Type("also the README")
		settle(tt)
		send := findIn(t, tt, "Next step")
		menu := findIn(t, tt, "Ways to send")
		if got := findIn(t, tt, "Stop"); got != stop || stop.X+stop.W > width-dockPad {
			t.Errorf("at %v: Stop moved from %v to %v or left the composer", width, stop, got)
		}
		if send.X+send.W > menu.X || menu.X+menu.W > stop.X {
			t.Errorf("at %v: overlapping controls %v %v %v", width, send, menu, stop)
		}
		a.draft.empty()
		settle(tt)
		if _, ok := tt.Find("Ways to send"); ok || findIn(t, tt, "Stop") != stop {
			t.Error("clearing the draft left the menu or moved Stop")
		}
	}
}

func TestNextStepAndItsMenu(t *testing.T) {
	r := newRig(t)
	r.running()
	for i, way := range []struct{ label, kind string }{
		{"Next step", contract.MessageSteer},
		{"Send at the next step", contract.MessageSteer},
		{"Send when the task ends", contract.MessageFollowUp},
		{"Interrupt and send", contract.MessageInterrupt},
	} {
		r.tt.Type("check this")
		r.tt.Frame()
		if i > 0 {
			if err := r.tt.Click("Ways to send"); err != nil {
				t.Fatal(err)
			}
			settle(r.tt)
		}
		if err := r.tt.Click(way.label); err != nil {
			t.Fatal(err)
		}
		r.until(way.label, func() bool {
			return r.daemon.count(func() int { return len(r.daemon.messages) }) == i+1
		})
		if got := r.daemon.messages[i]; got.Kind != way.kind || got.Text != "check this" {
			t.Fatalf("%s sent %+v", way.label, got)
		}
		r.typingAfter(way.label)
	}
}
