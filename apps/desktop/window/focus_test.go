package window

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
)

// typingAfter checks that the composer holds the focus after what a test
// did.
func (r *rig) typingAfter(what string) {
	r.t.Helper()
	r.tt.Advance(ended)
	if !r.typing {
		r.t.Errorf("the composer lost the focus after %s", what)
	}
}

// The composer keeps the focus after each thing that takes it elsewhere for
// a moment: a send, a model picked, a panel closed, another conversation
// and a new one.
func TestTheComposerKeepsTheFocus(t *testing.T) {
	r := newRig(t)
	r.say("hello", 0)
	r.pump("the conversation opens", func() bool { return r.app.selected == "s1" })
	r.typingAfter("the first message moved it to the foot")
	r.tt.Type("more")
	r.tt.Frame()
	if err := r.tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	r.typingAfter("a click on Send")
	if err := r.tt.Click("model-a"); err != nil {
		t.Fatal(err)
	}
	r.tt.Advance(ended)
	if err := r.tt.Click("model-b"); err != nil {
		t.Fatal(err)
	}
	r.typingAfter("a model was picked")
	if r.app.modelOpen || r.app.pickedModel != "model-b" {
		t.Errorf("picking a model left the panel open %v with %q", r.app.modelOpen, r.app.pickedModel)
	}
	r.openModels()
	r.tt.Key(0, ui.KeyEscape)
	r.typingAfter("Escape closed the panel")
	r.app.sessions = append(r.app.sessions, contract.SessionInfo{ID: "s2", Title: "Another task"})
	r.tt.Frame()
	if err := r.tt.Click("Another task"); err != nil {
		t.Fatal(err)
	}
	r.typingAfter("another conversation opened")
	if err := r.tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	r.typingAfter("New conversation")
}

// openModels opens the model panel with a click on its button.
func (r *rig) openModels() {
	r.t.Helper()
	label, _ := r.app.modelLabel()
	if err := r.tt.Click(label); err != nil {
		r.t.Fatal(err)
	}
	r.tt.Advance(ended)
	if !r.app.modelOpen {
		r.t.Fatal("the model panel did not open")
	}
}

// The model panel takes the arrows and Enter: it opens on the model in use,
// Down moves to the next, and Enter picks it and closes the panel.
func TestTheModelPanelTakesTheKeys(t *testing.T) {
	r := newRig(t)
	r.openModels()
	r.tt.Key(0, ui.KeyDown)
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Advance(ended)
	if r.app.modelOpen || r.app.pickedModel != "model-b" {
		t.Errorf("Down and Enter left the panel open %v with %q", r.app.modelOpen, r.app.pickedModel)
	}
}

// Escape closes an open panel first, and stops the Run only when no panel
// is open; a click outside a panel closes it too.
func TestEscapeClosesAPanelBeforeItStopsTheRun(t *testing.T) {
	r := newRig(t)
	r.running()
	r.openModels()
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Advance(ended)
	if r.app.modelOpen {
		t.Fatal("Escape left the panel open")
	}
	if n := r.daemon.count(func() int { return r.daemon.aborts }); n != 0 {
		t.Fatalf("Escape on a panel stopped the Run")
	}
	r.openModels()
	r.tt.ClickAt(rigWidth/2, headerHeight*2)
	r.tt.Advance(ended)
	if r.app.modelOpen {
		t.Fatal("a click outside left the panel open")
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	r.until("the stop reaches the Daemon", func() bool { return r.daemon.count(func() int { return r.daemon.aborts }) == 1 })
}

// Command+Down jumps to the end of a conversation scrolled up, from the
// composer as from anywhere.
func TestCommandDownJumpsToTheEnd(t *testing.T) {
	r := newRig(t)
	r.tt.SetSize(rigWidth, shortHeight)
	r.sampleUntil(lastToolResult)
	r.tt.Advance(ended)
	cv := r.app.convs["s1"]
	f := newFilm(t, r.tt, "jump-pill", ui.Rect{X: sidebarWidth, W: rigWidth - sidebarWidth, H: shortHeight})
	r.tt.Scroll(rigWidth/2+sidebarWidth/2, headerHeight+scrollUp, 0, -scrollUp)
	f.roll(filmFrames / 2)
	r.tt.Advance(ended)
	if cv.list.AtEnd() || !r.shows("Jump to latest") {
		t.Fatal("the view did not scroll up, or shows no way back")
	}
	r.tt.Key(ui.Cmd, ui.KeyDown)
	f.roll(filmFrames / 2)
	f.save()
	r.tt.Advance(ended)
	if !cv.list.AtEnd() || r.shows("Jump to latest") {
		t.Error("Command+Down did not jump to the end")
	}
}

// Tab moves from the composer through its controls in the order they show:
// the model, the context ring, then Stop and the ways to send.
func TestTabMovesThroughTheComposer(t *testing.T) {
	r := newRig(t)
	r.running()
	r.tt.Type("x")
	r.tt.Frame()
	if !r.typing {
		t.Fatal("the composer does not hold the focus")
	}
	for i, want := range []string{"model-a", "", "Stop", "Ways to send", "Send at the next step"} {
		r.tt.Key(0, ui.KeyTab)
		r.tt.Frame()
		if want != "" && !r.tt.Focused(want) {
			t.Fatalf("Tab %d did not reach %q", i+1, want)
		}
	}
}
