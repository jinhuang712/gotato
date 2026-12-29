package window

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// follow is one conversation whose Events the test sends, each time the window
// follows it anew from the first on, as the Daemon does.
type follow struct {
	*rig

	watcher Watcher
	sent    []core.Event
}

// newFollow opens s1, whose Run goes, with a follow-up of the person in its
// queue. s2 is the conversation beside it.
func newFollow(t *testing.T) (*follow, *conversation) {
	t.Helper()
	r := newRig(t)
	r.daemon.held = make(chan Watcher, 8)
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}, {ID: "s2", Title: "Another"}})
	r.app.open("s1")
	f := &follow{rig: r, watcher: <-r.daemon.held}
	f.put(core.RunStarted{Header: f.head()})
	f.watcher.CaughtUp()
	cv := r.app.convs.byID["s1"]
	r.until("the Run goes", func() bool { return cv.live.Peek().Run().Running })
	r.say("my follow-up", ui.Cmd)
	f.put(waiting(f.head(), "q1", "my follow-up"))
	r.until("the message waits", func() bool { return len(cv.live.Peek().Queue()) == 1 })
	return f, cv
}

func (f *follow) head() core.Header {
	h := core.NewHeader("s1", "run-1", 0)
	h.Number = uint64(len(f.sent)) + 1
	return h
}

func (f *follow) put(e core.Event) {
	f.sent = append(f.sent, e)
	f.watcher.Apply(e)
}

// stop ends the Run, which never took the message that waits.
func (f *follow) stop() {
	f.put(core.MessageDropped{Header: f.head(), MessageID: "q1", Source: core.MessageSourceFollowUp, Why: "run_ended"})
	f.put(core.RunEnded{Header: f.head(), Status: core.RunStatusCanceled})
}

// leave opens s2, which holds nothing.
func (f *follow) leave() {
	f.app.open("s2")
	(<-f.daemon.held).CaughtUp()
	f.until("s2 is read", func() bool { return f.app.convs.byID["s2"].read.Peek() })
}

// back opens s1 again, which sends every Event once more.
func (f *follow) back(cv *conversation) {
	f.t.Helper()
	f.app.open("s1")
	f.watcher = <-f.daemon.held
	f.again()
	f.until("s1 is read again", func() bool { return cv.read.Peek() && cv.live.Peek().Run().ID != "" })
}

// again sends every Event once more, from the first on.
func (f *follow) again() {
	for _, e := range f.sent {
		f.watcher.Apply(e)
	}
	f.watcher.CaughtUp()
}

// restored presses Restore draft and expects the composer to hold want.
func (r *rig) restored(want string) {
	r.t.Helper()
	r.clickNamed("Restore draft")
	settle(r.tt)
	if got := r.app.draft.Peek(); got != want {
		r.t.Errorf("Restore draft gives %q, want %q", got, want)
	}
}

// A message that a task did not take comes back also once the person looked at
// another conversation, and also when a task began since.
func TestADroppedMessageOutlivesALookElsewhere(t *testing.T) {
	t.Run("dropped, then looked away twice", func(t *testing.T) {
		f, cv := newFollow(t)
		f.stop()
		f.until("the line shows", func() bool { return f.shows("Restore draft") })
		for range 2 {
			f.leave()
			f.back(cv)
		}
		f.restored("my follow-up")
		f.leave()
		f.back(cv)
		if f.shows("Restore draft") {
			t.Error("a message restored once is offered again")
		}
	})
	t.Run("the stream begins again", func(t *testing.T) {
		f, cv := newFollow(t)
		f.stop()
		f.until("the line shows", func() bool { return f.shows("Restore draft") })
		old := cv.live.Peek()
		f.watcher.Reset()
		f.again()
		f.until("the timeline is new", func() bool { return cv.live.Peek() != old })
		f.restored("my follow-up")
	})
	t.Run("dropped while elsewhere", func(t *testing.T) {
		f, cv := newFollow(t)
		f.leave()
		f.stop()
		f.until("s1 is let go", func() bool { return cv.feed == nil })
		f.sent = append(f.sent, core.RunStarted{Header: f.head()})
		f.back(cv)
		f.restored("my follow-up")
	})
}

// A window that opens a conversation for the first time gives back a message that
// was dropped since the last task began, whoever sent it, and is silent about one
// from before.
func TestADroppedMessageOfAConversationJustOpened(t *testing.T) {
	for name, since := range map[string]bool{"a task began since": true, "nothing began since": false} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.daemon.held = make(chan Watcher, 1)
			r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
			r.app.open("s1")
			f := &follow{rig: r, watcher: <-r.daemon.held}
			f.put(waiting(f.head(), "q1", "from the command"))
			f.stop()
			if since {
				f.put(core.RunStarted{Header: f.head()})
				f.put(core.RunEnded{Header: f.head(), Status: core.RunStatusCompleted})
			}
			f.watcher.CaughtUp()
			f.until("s1 is read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
			if got := f.shows("Restore draft"); got == since {
				t.Fatalf("the window offers it back: %v", got)
			}
			if !since {
				f.restored("from the command")
			}
		})
	}
}

// earlier opens s1 and edits an earlier message of it, over a draft.
func (r *rig) earlier(t *testing.T) {
	t.Helper()
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}, {ID: "s2", Title: "Another"}})
	r.app.open("s1")
	cv := r.app.convs.byID["s1"]
	r.until("s1 is read", func() bool { return cv.read.Peek() })
	r.tt.Type("a draft")
	r.edits()
}

func (r *rig) edits() {
	r.app.editMessage(&timeline.Item{ID: "m1", Message: "m1", Text: "earlier text"})
	settle(r.tt)
}

// While the person edits an earlier message the composer is taken, so a message
// that was not sent waits in its line until the edit is over.
func TestAMessageNotSentWaitsForTheEdit(t *testing.T) {
	waits := func(t *testing.T, r *rig) {
		t.Helper()
		if got := r.app.draft.Peek(); got != "earlier text" {
			t.Errorf("the edit holds %q", got)
		}
		r.clickNamed("Restore draft")
		settle(r.tt)
		if got := r.app.draft.Peek(); got != "earlier text" {
			t.Errorf("Restore draft writes %q into the edit", got)
		}
		r.clickNamed("Cancel")
		settle(r.tt)
	}
	t.Run("refused before the edit", func(t *testing.T) {
		r := newRig(t)
		r.earlier(t)
		r.app.unsent.Set([]unsent{{session: "s1", text: "refused", why: "Why it was."}})
		settle(r.tt)
		waits(t, r)
		r.restored("refused\n\na draft")
	})
	t.Run("the first of a new conversation", func(t *testing.T) {
		r := newRig(t)
		r.earlier(t)
		r.app.unsent.Set([]unsent{{text: "refused", why: "Why it was."}})
		settle(r.tt)
		waits(t, r)
		r.restored("refused")
		r.app.open("s1")
		settle(r.tt)
		if got := r.app.draft.Peek(); got != "a draft" {
			t.Errorf("s1 lost its draft: got %q, want %q", got, "a draft")
		}
	})
	t.Run("refused during the edit", func(t *testing.T) {
		r := newRig(t)
		r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
		r.app.open("s1")
		r.until("s1 is read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
		r.daemon.slow = make(chan error)
		r.say("just sent", 0)
		r.edits()
		r.daemon.slow <- errRefused
		r.until("the refusal shows", func() bool { return r.shows(errRefused.Message) })
		waits(t, r)
		r.restored("just sent")
	})
	t.Run("dropped before the edit", func(t *testing.T) {
		f, _ := newFollow(t)
		f.stop()
		f.until("the line shows", func() bool { return f.shows("Restore draft") })
		f.edits()
		waits(t, f.rig)
		f.restored("my follow-up")
	})
	t.Run("taken back from the queue", func(t *testing.T) {
		k := newQueue(t, core.MessageSourceFollowUp)
		k.edits()
		k.pressOn("q1", "Edit")
		k.asked(1)
		k.until("the message is back", func() bool { return k.shows("Restore draft") })
		waits(t, k.rig)
		k.restored("text of q1")
	})
}

// A queued message taken back while the person opens another conversation waits
// for them in its own.
func TestAMessageTakenBackElsewhere(t *testing.T) {
	k := newQueue(t, core.MessageSourceFollowUp)
	k.app.convs.sessions.learn(func(all []contract.SessionInfo) []contract.SessionInfo {
		return append(all, contract.SessionInfo{ID: "s2", Title: "Another"})
	})
	k.app.editQueued("q1")
	k.app.open("s2")
	k.asked(1)
	k.until("the message waits", func() bool { return len(k.app.unsent.Peek()) == 1 })
	if got := k.app.draft.Peek(); got != "" {
		t.Errorf("the composer of another conversation holds %q", got)
	}
}

// The ways from Settings to the Agent write a message for the person, over what
// they were typing.
func TestAskingTheAgentKeepsTheDraft(t *testing.T) {
	for _, c := range []struct {
		page        settingsPage
		label, text string
	}{
		{pageRules, rulesAsk, rulesDraftText},
		{pageMCP, mcpAsk, "Help me set up or change an MCP server"},
		{pageModels, "", "Help me connect a provider or model"},
	} {
		for _, editing := range []bool{false, true} {
			r := newRig(t)
			if editing {
				r.earlier(t)
			} else {
				r.tt.Type("a draft")
			}
			ask := func() {
				r.app.openSettings(c.page)
				settle(r.tt)
				if c.label == "" {
					r.app.models.askTheAgent()
				} else {
					r.clickNamed(c.label)
				}
				settle(r.tt)
			}
			ask()
			got := r.app.draft.Peek()
			if !strings.HasPrefix(got, c.text) {
				t.Errorf("page %d, editing %v: the composer holds %q", c.page, editing, got)
			}
			if editing {
				if got != c.text && !strings.HasPrefix(got, c.text) || strings.HasSuffix(got, "\n\na draft") {
					t.Errorf("page %d, editing %v: leaked s1 draft into new conversation: %q", c.page, editing, got)
				}
			} else if !strings.HasSuffix(got, "\n\na draft") {
				t.Errorf("page %d, editing %v: lost new-conversation draft: %q", c.page, editing, got)
			}
			ask()
			if again := r.app.draft.Peek(); again != got {
				t.Errorf("page %d, editing %v: asked again, the composer holds %q", c.page, editing, again)
			}
			if editing {
				r.app.open("s1")
				settle(r.tt)
				if s1Draft := r.app.draft.Peek(); s1Draft != "a draft" {
					t.Errorf("page %d: s1 lost its draft after askAgent: got %q", c.page, s1Draft)
				}
			}
		}
	}
}

// Without a Daemon nothing can be sent, and Enter leaves the message in the
// composer with the reason over it.
func TestEnterWithNoDaemonKeepsTheMessage(t *testing.T) {
	a := New(Config{Post: func(fn func()) { fn() }, Home: "/home/sam", Problem: "The Daemon did not start: no room."})
	r := &cardRig{t, a, ui.NewTester(a.View, snapWidth, snapHeight)}
	settle(r.tt)
	r.tt.Type("a long task")
	r.tt.Key(0, ui.KeyEnter)
	settle(r.tt)
	r.saysAll("The Daemon did not start: no room.")
	a.startNew()
	a.draft.write("  ")
	r.tt.Key(0, ui.KeyEnter)
	if got := a.problem.Peek(); got != "" {
		t.Errorf("Enter with nothing typed says %q", got)
	}
	a.draft.empty()
	r.tt.Type("a long task")
	r.tt.Key(0, ui.KeyEnter)
	settle(r.tt)
	r.saysAll("The message was not sent: the Daemon did not start.")
	if got := a.draft.Peek(); got != "a long task" {
		t.Errorf("Enter leaves %q", got)
	}
}
