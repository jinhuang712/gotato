package window

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// coreScenes are the motions of a conversation and of the composer, built as
// the motion tests build them.
func coreScenes() []scene {
	return []scene{
		{name: "fold-opens", make: foldOpensScene},
		{name: "work-folds", make: workFoldsScene},
		{name: "reply-streams", make: replyStreamsScene},
		{name: "card-arrives", make: cardArrivesScene},
		{name: "brief-roll", make: briefRollScene},
		{name: "live-pulse", make: livePulseScene, lasts: markPeriod},
		{name: "sidebar", make: sidebarScene},
		{name: "composer-moves", make: composerMovesScene},
		{name: "button", make: buttonScene},
		{name: "efforts", make: effortsScene},
		{name: "effort-fades", make: effortFadesScene},
	}
}

// streamCut is the conversation of a window whose sidebar is shut, from the
// top to the middle.
var streamCut = ui.Rect{W: rigWidth, H: rigHeight / 2}

// foldOpensScene opens the work of an ended Run with a click on Worked.
func foldOpensScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newRig(t)
	r.alone()
	r.tt.Resize(rigWidth, tallHeight)
	for _, e := range r.sampleUntil(lastToolResult) {
		r.feed(e)
	}
	settle(r.tt)
	return r.tt, streamCut, func(roll func(int)) {
		if err := r.tt.Click("Worked"); err != nil {
			t.Fatal(err)
		}
		roll(30)
		if err := r.tt.Click("Worked"); err != nil {
			t.Fatal(err)
		}
	}
}

// workFoldsScene folds the work away as the model starts its reply.
func workFoldsScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newRig(t)
	r.alone()
	rest := r.sampleUntil(lastToolResult)
	settle(r.tt)
	return r.tt, streamCut, func(func(int)) {
		for _, e := range rest {
			r.feed(e)
			if isReply(e) {
				return
			}
		}
	}
}

// replyStreamsScene shows the reply as its pieces arrive.
func replyStreamsScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newRig(t)
	r.alone()
	r.tt.Resize(rigWidth, tallHeight)
	rest := r.sampleUntil(lastToolResult)
	settle(r.tt)
	return r.tt, streamCut, func(roll func(int)) {
		for _, e := range rest {
			d, ok := e.(core.TextDelta)
			if !ok {
				r.feed(e)
				continue
			}
			for from := 0; from < len(d.Text); from += 12 {
				piece := d
				piece.Text = d.Text[from:min(from+12, len(d.Text))]
				r.feed(piece)
				roll(3)
			}
		}
	}
}

// cardArrivesScene brings the progress card over the composer as the first
// call starts, while the message stands at the top.
func cardArrivesScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newRig(t)
	r.alone()
	rest := r.sampleUntil(func(e core.Event) bool {
		_, ok := e.(core.ReasoningDelta)
		return ok
	})
	settle(r.tt)
	return r.tt, ui.Rect{}, func(func(int)) {
		for _, e := range rest {
			r.feed(e)
			if s, ok := e.(core.ToolStarted); ok && s.CallID == "c2" {
				return
			}
		}
	}
}

// briefRollScene rolls the one line of brief work to the next call.
func briefRollScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newBriefRun(t, c2Done, ui.TesterOptions{})
	ring := workRing(t, r.tt)
	cut := ui.Rect{X: float32(ring.Min.X / snapScale), Y: float32(ring.Min.Y / snapScale), W: float32(ring.Dx() / snapScale), H: float32(ring.Dy() / snapScale)}
	return r.tt, cut, func(func(int)) { r.playUntil(startedCall("c4")) }
}

// livePulseScene is the live line of a Run that just started.
func livePulseScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newRig(t)
	r.alone()
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task", Running: true}})
	r.running()
	settle(r.tt)
	return r.tt, streamCut, func(func(int)) {}
}

// sidebarScene hides the sidebar and brings it back.
func sidebarScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newRig(t)
	return r.tt, ui.Rect{}, func(roll func(int)) {
		if err := r.tt.Click("Toggle sidebar"); err != nil {
			t.Fatal(err)
		}
		roll(40)
		if err := r.tt.Click("Toggle sidebar"); err != nil {
			t.Fatal(err)
		}
	}
}

// composerMovesScene sends the first message of a new conversation, which
// carries the composer to the foot.
func composerMovesScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newRig(t)
	return r.tt, ui.Rect{}, func(func(int)) {
		r.say("hello", 0)
		r.pump("the conversation opens", func() bool { return r.app.convs.selected.Peek() == "s1" })
	}
}

// buttonScene hovers the model's button, presses it and lets it go.
func buttonScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newRig(t)
	at, ok := r.tt.Find("model-a")
	if !ok {
		t.Fatal("the composer shows no model")
	}
	cut := ui.Rect{X: at.X - padControl*2, Y: at.Y - padControl*2, W: selectorWidth * 2, H: controlHeight * 3}
	pt := ui.Point{X: at.X, Y: at.Y}
	return r.tt, cut, func(roll func(int)) {
		r.tt.MoveTo(pt)
		roll(20)
		r.tt.Press(pt, 0)
		roll(12)
		r.tt.Release(pt)
		roll(6)
		r.tt.MoveTo(ui.Point{X: at.X, Y: at.Y - controlHeight*2})
	}
}

// effortsScene opens the effort menu and picks an effort.
func effortsScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newRig(t)
	at, _ := r.tt.Find("High")
	cut := ui.Rect{X: at.X - padControl*3, Y: at.Y - rigHeight/3, W: effortWidth + panelGap*4, H: rigHeight/3 + controlHeight*2}
	return r.tt, cut, func(roll func(int)) {
		if err := r.tt.Click("High"); err != nil {
			t.Fatal(err)
		}
		roll(40)
		if err := r.tt.Click("Low"); err != nil {
			t.Fatal(err)
		}
	}
}

// effortFadesScene picks a model with a long name, then one that takes no
// effort.
func effortFadesScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newRig(t)
	c := r.app.catalog.Peek()
	c.Models = append(c.Models, contract.ModelInfo{ID: "model-c", Name: "A model with a much longer name", Efforts: []string{"low", "high"}})
	r.app.catalog.hear(c)
	r.tt.Frame()
	at, _ := r.tt.Find("High")
	cut := ui.Rect{X: at.X - selectorWidth*2, Y: at.Y - controlHeight, W: selectorWidth * 3, H: controlHeight * 2}
	return r.tt, cut, func(roll func(int)) {
		r.app.picker.pickedModel.Set("model-c")
		roll(40)
		r.app.picker.pickedModel.Set("model-b")
	}
}
