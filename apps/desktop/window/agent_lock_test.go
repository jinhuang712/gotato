package window

import (
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// lockedNotes are the sub-agents of allAgents, with the one that runs the tests and
// the one that read the changelog locked.
func lockedNotes(t *testing.T) []anAgent {
	t.Helper()
	agents := allAgents(t)
	for i, one := range agents {
		agents[i].listed.Locked = one.name == "Run the tests" || one.name == "Read the changelog"
	}
	return agents
}

// A sub-agent that the Agent locked says so on its card, and its conversation has no
// composer. What a person writes or drops there goes nowhere, and Stop stays.
func TestALockedSubAgentTakesNoMessages(t *testing.T) {
	r := newRig(t)
	r.openAgents(lockedNotes(t))
	labels := r.tt.Texts()
	for name, locked := range map[string]bool{"Run the tests": true, "Read the changelog": true, "Write the notes": false} {
		at := slices.IndexFunc(labels, func(text string) bool { return strings.HasPrefix(text, name+", ") })
		if at < 0 || strings.HasSuffix(labels[at], ", locked") != locked {
			t.Errorf("the card of %q is locked: %v, want %v, in %q", name, !locked, locked, labels)
		}
	}
	r.app.draft.write("For the main one.")

	r.opensAgent("Run the tests", "h0")
	const why = "takes no messages"
	if text := strings.Join(r.tt.Texts(), " "); !strings.Contains(text, why) || r.tt.HasExactText("Add a message") {
		t.Errorf("the conversation of a locked sub-agent shows %q", r.tt.Texts())
	}
	r.tt.Type("Keep them short.")
	r.tt.Key(0, ui.KeyEnter)
	r.app.takeFiles([]string{"/tmp/a.txt"})
	settle(r.tt)
	if draft := r.app.draft.Peek(); draft != "" {
		t.Errorf("the draft of a locked sub-agent holds %q", draft)
	}
	if err := r.tt.Click("Stop"); err != nil {
		t.Fatal(err)
	}
	r.until("the Daemon stops it", func() bool { return r.daemon.count(func() int { return r.daemon.aborts }) == 1 })

	if err := r.tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if draft := r.app.draft.Peek(); draft != "For the main one." || strings.Contains(strings.Join(r.tt.Texts(), " "), why) {
		t.Errorf("back in the main conversation the draft holds %q, and the window shows %q", draft, r.tt.Texts())
	}
	r.tt.Type(" More.")
	if draft := r.app.draft.Peek(); draft != "For the main one. More." {
		t.Errorf("the composer took no words after the way back: %q", draft)
	}
}

func TestSnapshotLockedSubAgent(t *testing.T) {
	a := agentsApp(t, lockedNotes(t))
	snap(t, "sub-agents-locked", snapWidth, snapHeight, a.View)
	snapEach(t, "sub-agent-locked-open", image.Pt(snapWidth, snapHeight), a.View, func(tt *ui.Tester) {
		settle(tt)
		a.openAgent("h0", "c0")
	})
}
