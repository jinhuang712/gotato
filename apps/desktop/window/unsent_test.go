package window

import (
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// slowRig is a window in a new conversation, whose Daemon answers when the
// test says so.
func slowRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.daemon.slow = make(chan error)
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Another task"}})
	r.app.startNew()
	settle(r.tt)
	return r
}

// made has the Daemon make the new conversation and take its first message.
func (r *rig) made() {
	r.t.Helper()
	r.daemon.slow <- nil
	r.daemon.slow <- nil
	r.until("the conversation is made", func() bool { return r.app.convs.byID["s1"] != nil })
}

// The first message of a new conversation takes its time. What the person
// typed or opened meanwhile stays.
func TestASlowFirstMessage(t *testing.T) {
	t.Run("made while the person types on", func(t *testing.T) {
		r := slowRig(t)
		r.say("first", 0)
		r.tt.Type("second")
		r.made()
		if r.app.convs.selected.Peek() != "s1" || r.app.draft.Peek() != "second" {
			t.Errorf("the window shows %q, and the composer holds %q", r.app.convs.selected.Peek(), r.app.draft.Peek())
		}
	})
	t.Run("made while the person reads another", func(t *testing.T) {
		r := slowRig(t)
		r.say("first", 0)
		r.app.open("s2")
		r.made()
		if got := r.app.convs.selected.Peek(); got != "s2" {
			t.Errorf("the window went to %q", got)
		}
	})
	t.Run("made while the person starts another", func(t *testing.T) {
		r := slowRig(t)
		r.say("first", 0)
		r.app.startNew()
		r.made()
		if got := r.app.convs.selected.Peek(); got != "" {
			t.Errorf("the window went to %q", got)
		}
	})
	t.Run("made while the person is in Settings", func(t *testing.T) {
		r := slowRig(t)
		r.say("first", 0)
		r.app.ToggleSettings()
		r.made()
		if r.app.panes.shown() != paneSettings {
			t.Error("Settings closed")
		}
		r.app.ToggleSettings()
		if got := r.app.convs.selected.Peek(); got != "s1" {
			t.Errorf("behind Settings the window shows %q", got)
		}
	})
	t.Run("refused while the person types on", func(t *testing.T) {
		r := slowRig(t)
		r.say("first", 0)
		r.tt.Type("second")
		r.daemon.slow <- errRefused
		r.until("the refusal shows", func() bool { return r.shows(errRefused.Message) })
		if got := r.app.draft.Peek(); got != "first\n\nsecond" {
			t.Errorf("the composer holds %q", got)
		}
	})
}

// A new conversation that the Daemon did not make has no place in the list,
// so the window offers its message wherever the person is.
func TestAFirstMessageRefusedWhileElsewhere(t *testing.T) {
	r := slowRig(t)
	r.say("first", 0)
	r.app.open("s2")
	r.tt.Type("for another task")
	r.daemon.slow <- errRefused
	r.until("the refusal shows", func() bool { return r.shows("The first message of a new conversation was not sent") })
	if got := r.app.draft.Peek(); got != "for another task" {
		t.Errorf("the composer holds %q", got)
	}
	r.clickNamed("Restore draft")
	settle(r.tt)
	if r.app.convs.selected.Peek() != "" || r.app.draft.Peek() != "first" {
		t.Errorf("the window shows %q, and the composer holds %q", r.app.convs.selected.Peek(), r.app.draft.Peek())
	}
	if r.shows("not sent") {
		t.Error("the line stays after the message came back")
	}
	r.app.open("s2")
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "for another task" {
		t.Errorf("s2 lost its draft: got %q, want %q", got, "for another task")
	}
}

// Messages refused while the person is in another conversation wait in their
// own, files and all, and leave alone what the person types.
func TestAMessageRefusedWhileElsewhere(t *testing.T) {
	r := slowRig(t)
	r.running()
	r.pasteImage(pngOf(t, 4, 4, teal))
	r.tt.Type("look at this")
	r.say("", 0)
	r.say("and then this", 0)
	r.app.open("s2")
	r.tt.Type("for another task")
	r.daemon.slow <- errRefused
	r.daemon.slow <- errRefused
	r.until("both are refused", func() bool { return len(r.app.unsent.Peek()) == 2 })
	if got := r.app.draft.Peek(); got != "for another task" {
		t.Errorf("the composer holds %q", got)
	}
	if r.shows("not sent") {
		t.Errorf("another conversation shows %q", r.tt.Texts())
	}
	r.app.open("s1")
	r.until("the conversation says so", func() bool { return r.shows("2 messages were not sent") })
	r.clickNamed("Restore draft")
	settle(r.tt)
	if got, want := said(r.app.draft.Peek()), "[Image #1]look at this\n\nand then this"; got != want {
		t.Errorf("the composer holds %q, want %q", got, want)
	}
	if got := r.tiles(); !slices.Equal(got, []string{"Image #1"}) {
		t.Errorf("the composer shows %q", got)
	}
	if r.shows("not sent") {
		t.Error("the line stays after the messages came back")
	}
	r.app.open("s2")
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "for another task" {
		t.Errorf("s2 lost its draft: got %q, want %q", got, "for another task")
	}
}

// Messages that the Daemon refuses one after the other come back in the order
// they were sent, over what the person typed since.
func TestRefusedMessagesKeepTheirOrder(t *testing.T) {
	r := slowRig(t)
	r.running()
	r.say("first", 0)
	r.say("second", 0)
	r.tt.Type("typed since")
	r.daemon.slow <- errRefused
	r.until("the first is back", func() bool { return strings.HasPrefix(r.app.draft.Peek(), "first") })
	r.daemon.slow <- errRefused
	r.until("the second is back", func() bool { return strings.Contains(r.app.draft.Peek(), "second") })
	if got := r.app.draft.Peek(); got != "first\n\nsecond\n\ntyped since" {
		t.Errorf("the composer holds %q", got)
	}
}

// The reason a message came back stays when the Daemon takes the one after it,
// until the person sends again.
func TestTheReasonOfARefusalStays(t *testing.T) {
	r := slowRig(t)
	r.running()
	r.say("first", 0)
	r.say("second", 0)
	r.daemon.slow <- errRefused
	r.until("the refusal shows", func() bool { return r.shows(errRefused.Message) })
	r.daemon.slow <- nil
	<-r.app.convs.byID["s1"].lastSent
	r.until("both answers are taken", func() bool { return len(r.posts) == 0 })
	if r.app.draft.Peek() != "first" || !r.shows(errRefused.Message) {
		t.Errorf("with %q in the composer the window shows %q", r.app.draft.Peek(), r.tt.Texts())
	}
	r.say("", 0)
	settle(r.tt)
	if r.shows(errRefused.Message) {
		t.Error("the reason stays as the message is sent again")
	}
	r.daemon.slow <- nil
}

// A refusal that comes while the person composes a word with an input method
// leaves the word alone, and the message waits in its line.
func TestARefusalLeavesAWordUnderCompositionAlone(t *testing.T) {
	r := slowRig(t)
	r.running()
	r.say("first", 0)
	r.tt.Type("typed ")
	r.tt.Compose("ni", 2)
	r.daemon.slow <- errRefused
	r.until("the refusal shows", func() bool { return r.shows("not sent") || r.shows(errRefused.Message) })
	if !r.app.draft.field.Composing() || r.app.draft.Peek() != "typed " {
		t.Errorf("composing %v, with %q in the composer", r.app.draft.field.Composing(), r.app.draft.Peek())
	}
	r.tt.Type("你")
	r.clickNamed("Restore draft")
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "first\n\ntyped 你" {
		t.Errorf("the composer holds %q", got)
	}
}

// What could not be done is said until the person goes on.
func TestAProblemGoesAsThePersonGoesOn(t *testing.T) {
	for name, goOn := range map[string]func(*rig){
		"another conversation": func(r *rig) { r.app.open("s2") },
		"a new conversation":   func(r *rig) { r.app.startNew() },
		"a message":            func(r *rig) { r.say("go on", 0) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.running()
			r.app.problem.Set("The conversation could not be renamed.")
			settle(r.tt)
			if !r.shows("could not be renamed") {
				t.Fatal("the problem does not show")
			}
			goOn(r)
			r.until("the problem goes", func() bool { return !r.shows("could not be renamed") })
		})
	}
}

// Messages sent before the Daemon made the new conversation are messages of
// that conversation, in the order they were sent.
func TestMessagesSentBeforeTheConversationIsMade(t *testing.T) {
	r := slowRig(t)
	r.say("first", 0)
	r.say("second", 0)
	r.say("third", 0)
	for range 4 {
		r.daemon.slow <- nil
	}
	r.until("the last one is sent", func() bool { return r.daemon.count(func() int { return len(r.daemon.prompts) }) == 3 })
	r.until("the conversation shows", func() bool { return r.app.convs.selected.Peek() == "s1" })
	if made := r.daemon.count(func() int { return len(r.daemon.created) }); made != 1 {
		t.Errorf("three messages made %d conversations", made)
	}
	var sent []string
	for _, p := range r.daemon.prompts {
		sent = append(sent, p.Text)
	}
	if !slices.Equal(sent, []string{"first", "second", "third"}) {
		t.Errorf("the Daemon was sent %q", sent)
	}
}

// When the Daemon does not make the conversation, every message sent to it
// comes back, in order, and the next one asks for a conversation again.
func TestAConversationNotMadeGivesItsMessagesBack(t *testing.T) {
	r := slowRig(t)
	r.say("first", 0)
	r.say("second", 0)
	r.daemon.slow <- errRefused
	r.until("both are back", func() bool { return strings.Contains(r.app.draft.Peek(), "second") })
	if got := r.app.draft.Peek(); got != "first\n\nsecond" || !r.shows(errRefused.Message) {
		t.Errorf("the composer holds %q, and the window shows %q", got, r.tt.Texts())
	}
	r.say("", 0)
	r.made()
	if made := r.daemon.count(func() int { return len(r.daemon.created) }); made != 2 || r.app.convs.selected.Peek() != "s1" {
		t.Errorf("the window asked for %d conversations and shows %q", made, r.app.convs.selected.Peek())
	}
}

// A message sent in another new conversation is not one of the first.
func TestTwoNewConversationsAreTwo(t *testing.T) {
	r := slowRig(t)
	r.say("first", 0)
	r.app.startNew()
	r.say("second", 0)
	r.pump("both are asked for", func() bool { return r.daemon.count(func() int { return len(r.daemon.created) }) == 2 })
	for range 4 {
		r.daemon.slow <- nil
	}
}

// A message that comes back while the person writes elsewhere in the window
// leaves the keyboard where it is.
func TestARefusalLeavesTheKeyboardAlone(t *testing.T) {
	r := slowRig(t)
	r.running()
	r.say("first", 0)
	r.app.panes.showSearch()
	settle(r.tt)
	r.tt.Type("inv")
	r.daemon.slow <- errRefused
	r.until("the message is back", func() bool { return r.app.draft.Peek() == "first" })
	r.tt.Type("oice")
	if r.app.draft.Peek() != "first" || r.app.search.text.Peek() != "invoice" {
		t.Errorf("the composer holds %q, and the search %q", r.app.draft.Peek(), r.app.search.text.Peek())
	}
}
