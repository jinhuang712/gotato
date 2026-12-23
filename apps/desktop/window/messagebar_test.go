package window

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// chat plays the Events of one conversation that is open in a rig.
type chat struct {
	r      *rig
	number uint64
}

// newChat opens the conversation "s1" with no message yet.
func newChat(t *testing.T) *chat {
	t.Helper()
	r := newRig(t)
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	return &chat{r: r}
}

// head is the header of the next stored Event.
func (c *chat) head(run models.RunID) core.Header {
	h := core.NewHeader("s1", run, 1)
	c.number++
	h.Number = c.number
	return h
}

// ask starts a Run with a prompt, whose message has the ID "u-" and the
// prompt.
func (c *chat) ask(prompt string) models.RunID {
	run := models.RunID("run-" + prompt)
	c.r.feed(core.RunStarted{Header: c.head(run)})
	c.add(run, prompt, "prompt")
	return run
}

// add commits a message of the person to a Run.
func (c *chat) add(run models.RunID, text string, source core.MessageSource) {
	m := models.UserMessage(text)
	m.ID = models.MessageID("u-" + text)
	c.r.feed(core.MessageCommitted{Header: c.head(run), Message: m, Source: source})
}

// say plays a whole Run: a prompt and the reply to it.
func (c *chat) say(prompt, reply string) {
	run := c.ask(prompt)
	c.r.feed(core.ReplyEnded{Header: c.head(run), Message: models.Message{
		ID: models.MessageID("m-" + prompt), Role: models.RoleAssistant,
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: reply}},
	}})
	c.r.feed(core.RunEnded{Header: c.head(run), Status: core.RunStatusCompleted})
}

// button finds the button label in the bar under the message that shows
// text. The bar is the first thing under its message.
func (r *rig) button(text, label string) (ui.AccessInfo, bool) {
	r.t.Helper()
	at, ok := r.tt.Find(text)
	if !ok {
		r.t.Fatalf("the window shows no %q", text)
	}
	under := at.Y + at.H
	for _, info := range r.tt.AccessAll() {
		if b := info.Bounds; info.Name == label && b.Y >= under && b.Y < under+2*barHeight {
			return info, true
		}
	}
	return ui.AccessInfo{}, false
}

// act points at the message that shows text and clicks the button label of
// its bar.
func (r *rig) act(text, label string) {
	r.t.Helper()
	// The last message glides to the top, and one over it is out of view.
	r.tt.Advance(ended)
	if at, ok := r.tt.Find(text); ok && at.Y < headerHeight+streamPad {
		r.tt.Scroll(ui.Point{X: rigWidth/2 + sidebarWidth/2, Y: headerHeight + scrollUp}, 0, at.Y-headerHeight-streamPad)
		r.tt.Frame()
	}
	if err := r.tt.Hover(text); err != nil {
		r.t.Fatal(err)
	}
	info, ok := r.button(text, label)
	if !ok {
		r.t.Fatalf("the message %q has no %q", text, label)
	}
	r.tt.ClickAt(info.Bounds.Center())
	r.tt.Frame()
}

// sentPrompts waits until the Daemon was sent n prompts and returns them.
func (r *rig) sentPrompts(n int) []contract.Prompt {
	r.t.Helper()
	var got []contract.Prompt
	r.until("the Daemon takes the prompt", func() bool {
		r.daemon.mu.Lock()
		defer r.daemon.mu.Unlock()
		got = append(got[:0], r.daemon.prompts...)
		return len(got) >= n
	})
	return got
}

// Edit puts an earlier message in the composer, and Enter sends the changed
// text in its place. What the person was typing comes back.
func TestEditSendsAMessageInItsOwnPlace(t *testing.T) {
	c := newChat(t)
	c.say("first question", "first answer")
	c.say("second question", "second answer")
	r := c.r
	r.tt.Type("half a thought")
	r.act("first question", "Edit")
	if got := r.app.draft.Peek(); got != "first question" || !r.typing() {
		t.Fatalf("the composer holds %q, typing %v", got, r.typing())
	}
	if start, end := r.app.draft.field.TextSelection(); start != len("first question") || end != start {
		t.Errorf("the caret is at %d to %d, want the end of the text", start, end)
	}
	if !r.shows("Editing an earlier message") {
		t.Errorf("the composer does not say what it edits: %q", r.tt.Texts())
	}
	r.tt.Key(ui.Cmd, ui.KeyA)
	r.say("a better question", 0)
	got := r.sentPrompts(1)[0]
	if got.Text != "a better question" || got.Before != "u-first question" {
		t.Errorf("the Daemon was sent %+v", got)
	}
	if draft := r.app.draft.Peek(); draft != "half a thought" || r.shows("Editing an earlier message") {
		t.Errorf("the composer holds %q after the message, and shows %q", draft, r.tt.Texts())
	}
}

// Rewind leaves the composer as it is, and the next message takes the place
// of the one picked.
func TestRewindSendsTheNextMessageInPlace(t *testing.T) {
	c := newChat(t)
	c.say("first question", "first answer")
	c.say("second question", "second answer")
	r := c.r
	r.act("second question", "Rewind to here")
	if got := r.app.draft.Peek(); got != "" || !r.shows("Rewinding to an earlier message") {
		t.Fatalf("the composer holds %q and the window shows %q", got, r.tt.Texts())
	}
	r.say("another question", 0)
	if got := r.sentPrompts(1)[0]; got.Text != "another question" || got.Before != "u-second question" {
		t.Errorf("the Daemon was sent %+v", got)
	}
	r.say("and one more", 0)
	if got := r.sentPrompts(2)[1]; got.Before != "" {
		t.Errorf("the message after it was sent %+v, want no place of an earlier one", got)
	}
}

// A pick is taken back by Escape, by Cancel and by opening another
// conversation, and the composer then holds what it held before.
func TestAPickIsTakenBack(t *testing.T) {
	for name, leave := range map[string]func(*rig){
		"Escape": func(r *rig) { r.tt.Key(0, ui.KeyEscape) },
		"Cancel": func(r *rig) { r.pick("Cancel") },
		"leave":  func(r *rig) { r.app.startNew() },
	} {
		t.Run(name, func(t *testing.T) {
			c := newChat(t)
			c.say("first question", "first answer")
			r := c.r
			r.tt.Type("half a thought")
			r.act("first question", "Edit")
			leave(r)
			r.tt.Frame()
			if got := r.app.draft.Peek(); got != "half a thought" || r.app.draft.back.Peek() != (goingBack{}) {
				t.Errorf("the composer holds %q, with the pick %+v", got, r.app.draft.back.Peek())
			}
		})
	}
}

// A message the Daemon refuses to send in place of another goes back into
// the composer with its pick, so that Enter tries the same again.
func TestARefusedEditKeepsItsPlace(t *testing.T) {
	c := newChat(t)
	c.say("first question", "first answer")
	r := c.r
	r.daemon.refuse = errRefused
	r.act("first question", "Edit")
	r.tt.Key(0, ui.KeyEnter)
	r.until("the refusal shows", func() bool { return r.shows(errRefused.Message) })
	if got := r.app.draft.Peek(); got != "first question" || r.app.draft.back.Peek().before != "u-first question" {
		t.Errorf("the composer holds %q, with the pick %+v", got, r.app.draft.back.Peek())
	}
}

// Only a message that started a Run can be gone back to, and not while a Run
// goes. Every message can be copied.
func TestWhichMessagesCanBeGoneBackTo(t *testing.T) {
	c := newChat(t)
	c.say("first question", "first answer")
	c.add(c.ask("second question"), "one more thing", core.MessageSourceSteer)
	r := c.r
	r.tt.Frame()
	if info, ok := r.button("first question", "Edit"); !ok || !info.Disabled {
		t.Errorf("Edit while a Run goes: found %v, disabled %v", ok, info.Disabled)
	}
	for _, label := range []string{"Edit", "Rewind to here", "Fork from here"} {
		if _, ok := r.button("one more thing", label); ok {
			t.Errorf("a message a Run took while it went has %q", label)
		}
	}
	r.act("one more thing", "Copy")
	if got := r.tt.Clipboard(); got != "one more thing" {
		t.Errorf("Copy of the message gave %q", got)
	}
	r.act("first answer", "Copy")
	if got := r.tt.Clipboard(); got != "first answer" {
		t.Errorf("Copy of the reply gave %q", got)
	}
}

// A right click on a message offers what its bar does: all of it on a message
// that started a Run, with Edit and Rewind off while one goes, and Copy alone on
// any other.
func TestTheMenuOfAMessage(t *testing.T) {
	c := newChat(t)
	c.say("first question", "first answer")
	r := c.r
	settle(r.tt)
	rightClicked(t, r.tt, "first question")
	r.tt.Key(0, ui.KeyE)
	r.tt.Frame()
	if got := r.app.draft.Peek(); got != "first question" || r.app.draft.back.Peek().before != "u-first question" {
		t.Errorf("after Edit the composer holds %q, with the pick %+v", got, r.app.draft.back.Peek())
	}
	r.app.draft.stayHere()
	run := c.ask("second question")
	r.tt.Advance(ended)
	rightClicked(t, r.tt, "second question")
	r.tt.Key(0, ui.KeyE)
	r.tt.Key(0, ui.KeyR)
	if !menuOpen(r.tt) || r.app.draft.back.Peek().before != "" {
		t.Errorf("while a Run goes the pick is %+v", r.app.draft.back.Peek())
	}
	r.tt.Key(0, ui.KeyEscape)
	c.add(run, "one more thing", core.MessageSourceSteer)
	r.tt.Advance(ended)
	rightClicked(t, r.tt, "one more thing")
	r.tt.Key(0, ui.KeyF)
	if !menuOpen(r.tt) || r.app.forking {
		t.Error("a message a Run took while it went can be forked from")
	}
}

// Fork opens a second conversation from before the message, with the message
// in the composer, also while a Run goes and once for a double click. What the
// person was typing stays.
func TestForkOpensASecondConversation(t *testing.T) {
	for typed, want := range map[string]string{"": "second question", "half a thought": "half a thought"} {
		t.Run("typed "+typed, func(t *testing.T) {
			c := newChat(t)
			c.say("first question", "first answer")
			c.ask("second question")
			r := c.r
			r.tt.Type(typed)
			r.act("second question", "Fork from here")
			r.act("second question", "Fork from here")
			r.until("the fork opens", func() bool { return r.app.convs.selected.Peek() == "s1-fork" })
			r.tt.Frame()
			if got := r.app.draft.Peek(); got != want || !r.typing() {
				t.Errorf("the composer holds %q, typing %v, want %q", got, r.typing(), want)
			}
			if !r.shows("A task (fork)") {
				t.Errorf("the list does not show the fork: %q", r.tt.Texts())
			}
			r.daemon.mu.Lock()
			defer r.daemon.mu.Unlock()
			if forks := r.daemon.forks; len(forks) != 1 || forks[0].Before != "u-second question" {
				t.Errorf("the Daemon was asked for %+v", forks)
			}
		})
	}
}

// A fork the Daemon refuses leaves the person where they are, with the reason.
func TestARefusedForkSaysWhy(t *testing.T) {
	c := newChat(t)
	c.say("first question", "first answer")
	r := c.r
	r.daemon.refuse = errRefused
	r.act("first question", "Fork from here")
	r.until("the refusal shows", func() bool { return r.shows(errRefused.Message) })
	if got := r.app.convs.selected.Peek(); got != "s1" {
		t.Errorf("the window opened %q", got)
	}
}

// The bar under a message shows only with the pointer on the message, and
// nothing moves as it comes.
func TestTheBarShowsUnderThePointer(t *testing.T) {
	c := newChat(t)
	c.say("first question", "first answer")
	r := c.r
	settle(r.tt)
	info, ok := r.button("first question", "Edit")
	if !ok {
		t.Fatal("the message has no Edit")
	}
	before, _ := r.tt.Find("first answer")
	bar := func() *image.RGBA { return rows(r.tt, info.Bounds.Y, info.Bounds.Y+info.Bounds.H) }
	r.tt.MoveTo(ui.Point{X: 1, Y: 1})
	settle(r.tt)
	rest := bar()
	if err := r.tt.Hover("first question"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if same(rest, bar()) {
		t.Error("the bar looks the same with the pointer on its message")
	}
	if after, _ := r.tt.Find("first answer"); after != before {
		t.Errorf("the reply moved from %v to %v", before, after)
	}
}

// A message's time says as much of its day as the person needs.
func TestMessageTime(t *testing.T) {
	now := time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)
	for want, at := range map[string]time.Time{
		"10:05":              time.Date(2026, 12, 8, 10, 5, 0, 0, time.UTC),
		"Dec 7, 23:59":       time.Date(2026, 12, 7, 23, 59, 0, 0, time.UTC),
		"Dec 8 2025, 10:05":  time.Date(2025, 12, 8, 10, 5, 0, 0, time.UTC),
		"01:30":              time.Date(2026, 12, 8, 3, 30, 0, 0, time.FixedZone("", 2*60*60)),
		"Dec 31 2025, 23:00": time.Date(2026, 1, 1, 1, 0, 0, 0, time.FixedZone("", 2*60*60)),
	} {
		if got := messageTime(at, now); got != want {
			t.Errorf("messageTime(%v) = %q, want %q", at, got, want)
		}
	}
}

func TestSnapshotMessageBar(t *testing.T) {
	c := newChat(t)
	c.say("Sort my downloads folder by type", "Done. Pictures, documents and installers each have a folder of their own.")
	c.say("Now split each folder by month", "Each folder is split by month now.")
	film := newFilm(t, c.r.tt, "message-bar", ui.Rect{})
	if err := c.r.tt.Hover("Now split each folder by month"); err != nil {
		t.Fatal(err)
	}
	settle(c.r.tt)
	film.shoot()
	c.r.act("Now split each folder by month", "Edit")
	settle(c.r.tt)
	film.shoot()
	film.save()
}
