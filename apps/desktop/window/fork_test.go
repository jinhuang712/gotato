package window

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Fork in the menu of a conversation's card opens a second conversation that
// holds all of the first, and leaves what the person was typing.
func TestForkOfAWholeConversation(t *testing.T) {
	r := listedRig(t, false)
	r.app.draft.write("half a thought")
	rightClicked(t, r.tt, "A task")
	r.tt.Key(0, ui.KeyF)
	r.until("the fork opens", func() bool { return r.app.convs.selected.Peek() == "s1-fork" })
	r.tt.Frame()
	if got := r.app.draft.Peek(); got != "half a thought" || !r.shows("A task (fork)") {
		t.Errorf("the composer holds %q, and the window shows %q", got, r.tt.Texts())
	}
	r.daemon.mu.Lock()
	defer r.daemon.mu.Unlock()
	if forks := r.daemon.forks; len(forks) != 1 || forks[0].Before != "" {
		t.Errorf("the Daemon was asked for %+v", forks)
	}
}

// A conversation whose Run goes cannot be forked whole, and a fork the Daemon
// refuses says why.
func TestAWholeForkThatCannotBe(t *testing.T) {
	r := listedRig(t, true)
	rightClicked(t, r.tt, "A task")
	r.tt.Key(0, ui.KeyF)
	if !menuOpen(r.tt) || r.app.forking {
		t.Error("a conversation whose Run goes was forked")
	}
	r = listedRig(t, false)
	r.daemon.refuse = errRefused
	rightClicked(t, r.tt, "A task")
	r.tt.Key(0, ui.KeyF)
	r.until("the refusal shows", func() bool { return r.shows(errRefused.Message) })
}
