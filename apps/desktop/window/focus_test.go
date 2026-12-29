package window

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// typingAfter checks that the composer holds the focus after what a test
// did.
func (r *rig) typingAfter(what string) {
	r.t.Helper()
	r.tt.Advance(ended)
	if !r.typing() {
		r.t.Errorf("the composer lost the focus after %s", what)
	}
}

// The composer keeps the focus after each thing that takes it elsewhere for
// a moment: a send, a model picked, a panel closed, another conversation
// and a new one.
func TestTheComposerKeepsTheFocus(t *testing.T) {
	r := newRig(t)
	r.say("hello", 0)
	r.pump("the conversation opens", func() bool { return r.app.convs.selected.Peek() == "s1" })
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
	if r.app.picker.modelOpen.Peek() || r.app.picker.pickedModel.Peek() != "model-b" {
		t.Errorf("picking a model left the panel open %v with %q", r.app.picker.modelOpen.Peek(), r.app.picker.pickedModel.Peek())
	}
	r.openModels()
	r.tt.Key(0, ui.KeyEscape)
	r.typingAfter("Escape closed the panel")
	r.app.convs.sessions.hear(append(slices.Clone(r.app.convs.sessions.Peek()), contract.SessionInfo{ID: "s2", Title: "Another task"}))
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
	label := r.app.picker.modelLabel().name
	if err := r.tt.Click(label); err != nil {
		r.t.Fatal(err)
	}
	r.tt.Advance(ended)
	if !r.app.picker.modelOpen.Peek() {
		r.t.Fatal("the model panel did not open")
	}
}

// openEfforts opens the menu of the efforts with a click on its button.
func (r *rig) openEfforts() {
	r.t.Helper()
	if err := r.tt.Click(effortName(r.app.picker.effort())); err != nil {
		r.t.Fatal(err)
	}
	r.tt.Advance(ended)
	if !r.app.picker.effortOpen.Peek() {
		r.t.Fatal("the effort menu did not open")
	}
}

// The effort menu takes the arrows and Enter as the model panel does, and
// Escape closes it before it stops the Run.
func TestTheEffortMenuTakesTheKeys(t *testing.T) {
	r := newRig(t)
	r.running()
	r.openEfforts()
	r.tt.Key(0, ui.KeyUp)
	r.tt.Key(0, ui.KeyEnter)
	r.typingAfter("an effort was picked")
	if r.app.picker.effortOpen.Peek() || r.app.picker.pickedEffort.Peek() != "low" {
		t.Errorf("Up and Enter left the menu open %v with %q", r.app.picker.effortOpen.Peek(), r.app.picker.pickedEffort.Peek())
	}
	r.openEfforts()
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Advance(ended)
	if r.app.picker.effortOpen.Peek() {
		t.Fatal("Escape left the menu open")
	}
	if n := r.daemon.count(func() int { return r.daemon.aborts }); n != 0 {
		t.Error("Escape on the menu stopped the Run")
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
	if r.app.picker.modelOpen.Peek() || r.app.picker.pickedModel.Peek() != "model-b" {
		t.Errorf("Down and Enter left the panel open %v with %q", r.app.picker.modelOpen.Peek(), r.app.picker.pickedModel.Peek())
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
	if r.app.picker.modelOpen.Peek() {
		t.Fatal("Escape left the panel open")
	}
	if n := r.daemon.count(func() int { return r.daemon.aborts }); n != 0 {
		t.Fatal("Escape on a panel stopped the Run")
	}
	r.openModels()
	r.tt.ClickAt(ui.Point{X: rigWidth / 2, Y: headerHeight * 2})
	r.tt.Advance(ended)
	if r.app.picker.modelOpen.Peek() {
		t.Fatal("a click outside left the panel open")
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	r.until("the stop reaches the Daemon", func() bool { return r.daemon.count(func() int { return r.daemon.aborts }) == 1 })
}

// Escape in the composer closes Find first, and stops the Run as it is pressed
// again. A panel over the composer closes before both, and Interrupt still
// sends while Find is open.
func TestEscapeClosesFindBeforeItStopsTheRun(t *testing.T) {
	r := keymapRig(t, map[string]string{"escape": "CmdOrCtrl+G"})
	cv := r.running()
	escape := func() {
		r.tt.Key(ui.Cmd, ui.KeyG)
		r.tt.Advance(ended)
	}
	find := func() {
		r.t.Helper()
		r.tt.Key(ui.Cmd, ui.KeyF)
		r.tt.Advance(ended)
		r.tt.Type("abc")
		field := r.app.draft.field.LayoutBounds()
		r.tt.ClickAt(ui.Point{X: field.X + field.W/2, Y: field.Y + field.H/2})
		r.tt.Advance(ended)
		if !r.app.find.open.Peek() || !r.typing() {
			t.Fatal("Find is not open beside a composer with the focus")
		}
	}

	find()
	r.openModels()
	escape()
	if r.app.picker.modelOpen.Peek() || !r.app.find.open.Peek() || cv.stopAsked.Peek() != "" {
		t.Fatal("Escape on a panel did more than close it")
	}
	escape()
	if r.app.find.open.Peek() || cv.stopAsked.Peek() != "" {
		t.Fatalf("Escape left Find open %v, and asked to stop %q", r.app.find.open.Peek(), cv.stopAsked.Peek())
	}
	r.typingAfter("Escape closed Find")

	find()
	r.tt.Type("now")
	r.tt.Key(ui.Alt, ui.KeyPeriod)
	r.until("the interrupt is sent", func() bool { return r.sentSoFar() == 1 })
	if m := r.daemon.messages[0]; m.Kind != contract.MessageInterrupt || m.Text != "now" {
		t.Errorf("with Find open, Interrupt sent %+v", m)
	}
	escape()
	if n := r.daemon.count(func() int { return r.daemon.aborts }); n != 0 || cv.stopAsked.Peek() != "" {
		t.Fatal("Escape stopped the Run while Find was open")
	}
	escape()
	r.until("the stop reaches the Daemon", func() bool { return r.daemon.count(func() int { return r.daemon.aborts }) == 1 })
}

// Escape in the composer closes Find before it takes back the earlier message
// picked to go back to.
func TestEscapeClosesFindBeforeItStaysHere(t *testing.T) {
	k := newTalk(t)
	k.exchange("First", "One")
	k.tt.Key(ui.Cmd, ui.KeyF)
	k.rest()
	k.app.draft.rewindTo(k.app.convs.byID["s1"].live.Peek().Items()[0])
	k.typingAfter("an earlier message was picked")
	k.tt.Key(0, ui.KeyEscape)
	k.rest()
	if k.app.find.open.Peek() || k.app.draft.back.Peek().key == "" {
		t.Fatalf("Escape left Find open %v, with the pick %+v", k.app.find.open.Peek(), k.app.draft.back.Peek())
	}
	k.tt.Key(0, ui.KeyEscape)
	k.rest()
	if k.app.draft.back.Peek().key != "" {
		t.Error("Escape again left the pick")
	}
}

// Command+Down jumps to the end of a conversation scrolled up, from the
// composer as from anywhere.
func TestCommandDownJumpsToTheEnd(t *testing.T) {
	r := newRig(t)
	r.tt.Resize(rigWidth, shortHeight)
	r.sampleUntil(lastToolResult)
	r.tt.Advance(ended)
	cv := r.app.convs.byID["s1"]
	f := newFilm(t, r.tt, "jump-pill", ui.Rect{X: sidebarWidth, W: rigWidth - sidebarWidth, H: shortHeight})
	r.tt.Scroll(ui.Point{X: rigWidth/2 + sidebarWidth/2, Y: headerHeight + scrollUp}, 0, -scrollUp)
	f.roll(filmFrames / 2)
	r.tt.Advance(ended)
	if cv.view.list.AtEnd() || !r.shows("Jump to latest") {
		t.Fatal("the view did not scroll up, or shows no way back")
	}
	r.tt.Key(ui.Cmd, ui.KeyDown)
	f.roll(filmFrames / 2)
	f.save()
	r.tt.Advance(ended)
	if !cv.view.list.AtEnd() || r.shows("Jump to latest") {
		t.Error("Command+Down did not jump to the end")
	}
}

// Tab moves from the composer through its controls in the order they show:
// the size, the model, the effort, the ways to send, then Stop.
func TestTabMovesThroughTheComposer(t *testing.T) {
	r := newRig(t)
	r.running()
	r.tt.Type("x")
	r.tt.Frame()
	if !r.typing() {
		t.Fatal("the composer does not hold the focus")
	}
	for i, want := range []string{"Expand composer", "model-a", "High", "Send at the next step", "Ways to send", "Stop"} {
		r.tt.Key(0, ui.KeyTab)
		r.tt.Frame()
		if !r.tt.Focused(want) {
			t.Fatalf("Tab %d did not reach %q", i+1, want)
		}
	}
}

func TestEffortMenuClosesWhenItsButtonHides(t *testing.T) {
	r := newRig(t)
	r.running()
	r.openEfforts()
	r.tt.Resize(320, rigHeight)
	settle(r.tt)
	if r.app.picker.effortOpen.Peek() || !r.app.stoppable() {
		t.Error("the hidden effort menu still intercepts Escape")
	}
	r.tt.Resize(rigWidth, rigHeight)
	settle(r.tt)
	r.typingAfter("the effort button returned")
}

func TestSendMenuClosesWhenTheRunEnds(t *testing.T) {
	r := newRig(t)
	cv := r.running()
	r.tt.Type("keep this")
	r.tt.Frame()
	if err := r.tt.Click("Ways to send"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if !r.app.compose.sendOpen.Peek() {
		t.Fatal("the send menu did not open")
	}
	r.endRun(cv)
	if r.app.compose.sendOpen.Peek() || r.app.draft.Peek() != "keep this" {
		t.Error("the Run ended with the send menu open or the draft lost")
	}
	r.typingAfter("the Run ended")
}
