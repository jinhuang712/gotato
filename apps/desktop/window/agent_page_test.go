package window

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// opensAgent opens the sub-agent named name, whose Session is id, at its card, and
// returns where the card was.
func (r *rig) opensAgent(name, id string) ui.Rect {
	r.t.Helper()
	at := boxOf(r.t, r.tt, name)
	r.tt.ClickAt(at.Center())
	r.until("the sub-agent opens", func() bool {
		cv := r.app.convs.currentPeek()
		return cv != nil && cv.id == id && cv.read.Peek()
	})
	return at
}

// A click on a card opens the conversation of its sub-agent in the place of the one
// that started it. The header names both, the sidebar stays where it is, and the top
// left leads back to where the person was.
func TestACardOpensItsSubAgent(t *testing.T) {
	for name, back := range map[string]func(*rig) error{
		"the button": func(r *rig) error { return r.tt.Click("Back") },
		"the line":   func(r *rig) error { return r.tt.Click("Sub-agent of A task") },
		"the chord":  func(r *rig) error { r.tt.Key(ui.Cmd, ui.KeyBracketLeft); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.openAgents(allAgents(t))
			r.tt.Type("for the Agent")
			was := r.opensAgent("Write the notes", "h2")
			if !r.past("Keep them short.") || r.past("Get the release ready.") || r.past("Toggle sidebar") || r.past("for the Agent") {
				t.Errorf("the sub-agent shows %q", r.tt.Texts())
			}
			if got := boxOf(t, r.tt, "Write the notes"); got.Y > headerHeight {
				t.Errorf("its name is at %v, want it in the header", got)
			}
			if !r.typing() || r.app.convs.root() != "s1" {
				t.Errorf("the composer has the focus: %v, and the sidebar stands at %q", r.typing(), r.app.convs.root())
			}
			if err := back(r); err != nil {
				t.Fatal(err)
			}
			settle(r.tt)
			if r.app.convs.selected.Peek() != "s1" || r.app.inAgent() || !r.past("for the Agent") {
				t.Fatalf("the way back leads to %q: %q", r.app.convs.selected.Peek(), r.tt.Texts())
			}
			if got := boxOf(t, r.tt, "Write the notes"); got != was {
				t.Errorf("the card is at %v, and was at %v", got, was)
			}
		})
	}
}

// boxesOf moves the clock on in steps and gives where the text name shows at each.
func (r *rig) boxesOf(name string, steps int) []ui.Rect {
	boxes := make([]ui.Rect, steps)
	for i := range boxes {
		r.tt.Advance(doorSettles / time.Duration(steps))
		boxes[i] = boxOf(r.t, r.tt, name)
	}
	return boxes
}

// The name of a card moves up to the title, step by step and without a turn, and down
// again on the way back. A person who asks for less motion sees neither move.
func TestADoorMovesTheNameToTheTitle(t *testing.T) {
	const steps = 14
	for _, calm := range []bool{false, true} {
		r := newRig(t)
		r.openAgents(allAgents(t))
		r.tt.SetReduceMotion(calm)
		r.tt.Frame()
		from := boxOf(t, r.tt, "Write the notes")
		r.tt.ClickAt(from.Center())
		up := r.boxesOf("Write the notes", steps)
		if err := r.tt.Click("Back"); err != nil {
			t.Fatal(err)
		}
		down := r.boxesOf("Write the notes", steps)
		slices.Reverse(down)
		for way, boxes := range map[string][]ui.Rect{"in": up, "out": down} {
			places := map[float32]bool{}
			for i, at := range boxes {
				places[at.Y] = true
				if i > 0 && at.Y > boxes[i-1].Y {
					t.Errorf("less motion %v, on the way %s the name turns at %v: %v", calm, way, i, boxes)
				}
			}
			if moved := len(places) > 2; moved == calm {
				t.Errorf("less motion %v, on the way %s the name was at %v", calm, way, boxes)
			}
		}
	}
}

// A conversation that the person goes back to is followed while its sub-agent is
// open, and both are let go as another one opens.
func TestTheWayBackIsFollowed(t *testing.T) {
	r := newRig(t)
	r.openAgents(allAgents(t))
	parent := r.app.convs.byID["s1"]
	r.opensAgent("Read the changelog", "h7")
	child := r.app.convs.byID["h7"]
	r.app.convs.letGo("s1")
	if parent.feed == nil || child.feed == nil {
		t.Fatalf("the conversation is followed: %v, its sub-agent: %v", parent.feed != nil, child.feed != nil)
	}
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task", Running: true}, {ID: "s2", Title: "Another"}})
	r.app.open("s2")
	r.until("the sub-agent is let go", func() bool { return child.feed == nil })
	if r.app.inAgent() || r.app.convs.root() != "s2" {
		t.Errorf("the open conversation is at %q", r.app.convs.root())
	}
}

// The menu of an opened sub-agent holds what one can do with it. It has no title of
// its own to change, and is no conversation to fork or delete.
func TestTheMenuOfAnOpenedSubAgent(t *testing.T) {
	r := newRig(t)
	r.openAgents(allAgents(t))
	r.opensAgent("Write the notes", "h2")
	if err := r.tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	for want, shows := range map[string]bool{"Pause": true, "Stop": true, "Copy as Markdown": true, "Rename": false, "Fork": false, "Delete": false} {
		if r.tt.HasExactText(want) != shows {
			t.Errorf("the menu shows %q: %v, want %v", want, !shows, shows)
		}
	}
	r.pick("Pause")
	r.until("the Daemon pauses it", func() bool { return r.daemon.count(func() int { return len(r.daemon.holds) }) == 1 })
	if r.daemon.holds[0] != "pause h2" {
		t.Errorf("the Daemon was asked to %q", r.daemon.holds[0])
	}
}

// A message that the Daemon refused for a sub-agent stays with it. The list of
// conversations leaves sub-agents out, and one it does not know is gone.
func TestARefusedMessageStaysWithItsSubAgent(t *testing.T) {
	r := newRig(t)
	r.openAgents(allAgents(t))
	r.app.unsent.Set([]unsent{{session: "h2", text: "Keep them short."}, {session: "gone", text: "Hello."}})
	r.app.reconcileUnsentSessions([]contract.SessionInfo{{ID: "s1"}})
	if got := r.app.unsent.Peek(); got[0].session != "h2" || got[1].session != "" {
		t.Errorf("the refused messages are of %q and %q, want of the sub-agent and of none", got[0].session, got[1].session)
	}
}
