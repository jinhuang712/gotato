package window

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// The keys step through the zooms and stop at either end, and a zoom
// between two steps goes to the next one.
func TestZoomNext(t *testing.T) {
	for _, c := range []struct {
		z    float32
		way  int
		want float32
	}{
		{1, 1, 1.1}, {1, -1, 0.9}, {1.25, 1, 1.5}, {2, 1, 2}, {0.8, -1, 0.8}, {1.3, 1, 1.5}, {1.3, -1, 1.25},
	} {
		if got := zoomNext(c.z, c.way); got != c.want {
			t.Errorf("zoomNext(%v, %d) = %v, want %v", c.z, c.way, got, c.want)
		}
	}
}

// Cmd+= and Cmd+- zoom the whole window a step and Cmd+0 brings it back to
// its size, as the menu's items do, and the content lays out in the room
// the zoom leaves it.
func TestTheKeysZoomTheWindow(t *testing.T) {
	r := newRig(t)
	zoomed := func(want float32) {
		t.Helper()
		r.tt.Frame()
		if got := r.app.prefs.Peek().Zoom; got != want {
			t.Errorf("the zoom is %v, want %v", got, want)
		}
		if got, wide := r.app.room.size.Peek().Width, rigWidth/want; got < wide-1 || got > wide+1 {
			t.Errorf("the content is %v wide, want %v", got, wide)
		}
	}
	r.tt.Key(ui.Cmd, ui.KeyEqual)
	zoomed(1.1)
	r.tt.Key(ui.Cmd, ui.KeyMinus)
	r.tt.Key(ui.Cmd, ui.KeyMinus)
	zoomed(0.9)
	r.tt.Key(ui.Cmd, ui.Key0)
	zoomed(1)
	// The menu's items zoom too, while the composer has the focus.
	if !r.typing() {
		t.Error("the composer does not have the focus")
	}
	r.app.ZoomIn()
	zoomed(1.1)
	r.app.ZoomOut()
	zoomed(1)
	r.app.ZoomIn()
	r.app.ActualSize()
	zoomed(1)
}

// The sidebar folds while the window has too little room for it beside
// the conversation, comes back with the room, and shows there once the
// person asks for it.
func TestTheSidebarMakesRoom(t *testing.T) {
	r := newRig(t)
	side := func(want bool, why string) {
		t.Helper()
		settle(r.tt)
		if _, got := r.tt.Find("New conversation"); got != want {
			t.Errorf("%s: the sidebar shows %v, want %v", why, got, want)
		}
	}
	side(true, "at the window's size")
	r.app.room.zoomTo(1.5)
	side(false, "zoomed in")
	r.app.ToggleSidebar()
	side(true, "asked for while zoomed in")
	r.app.room.zoomTo(1)
	side(true, "back at the window's size")
	r.app.ToggleOverview()
	side(false, "beside the Overview")
	r.app.ToggleOverview()
	side(true, "once the Overview closes")
	r.app.ToggleSidebar()
	r.app.room.zoomTo(1.5)
	r.app.room.zoomTo(1)
	side(false, "hidden by the person, after a zoom")
}

// While the window is low, the cards over the composer stand as one line,
// whatever size the person gave them, and open again with the room.
func TestTheCardsOverTheComposerMakeRoom(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	tt := ui.NewTester(a.View, snapWidth, snapHeight)
	open := func(want bool, why string) {
		t.Helper()
		settle(tt)
		if _, got := tt.Find("Progress"); got != want {
			t.Errorf("%s: the progress card is open %v, want %v", why, got, want)
		}
		if _, ok := tt.Find("Run the window tests"); !ok {
			t.Errorf("%s: the card does not say the step under way", why)
		}
	}
	open(true, "at the window's size")
	tt.Resize(snapWidth, roomLow-1)
	open(false, "in a low window")
	tt.Resize(snapWidth, snapHeight)
	open(true, "back at the window's size")
}

// With every card large over the composer, the last ones stand as one line, so
// that the conversation and the composer keep their room at every size of the
// window. The card that the person makes large stays open and another gives way,
// and all are open again in a window with room for them.
func TestLargeCardsLeaveRoomForTheComposer(t *testing.T) {
	r := newCardRig(t)
	r.app.prefs.change(func(p *Prefs) {
		p.Cards = p.layout()
		for i := range p.Cards {
			p.Cards[i].Place, p.Cards[i].Size = placeComposer, cardLarge
		}
	})
	cards := r.app.prefs.Peek().Cards
	inView := func(why string, height float32) {
		t.Helper()
		settle(r.tt)
		send, ok := r.tt.Find("Send")
		if !ok || send.Y < 0 || send.Y+send.H > height {
			t.Errorf("%s: the send button stands at %v of %v", why, send, height)
		}
		if top := r.app.lift.fields[placeComposer].LayoutBounds().Y; top < headerHeight+100 {
			t.Errorf("%s: the cards reach up to %v", why, top)
		}
	}
	for _, height := range []float32{roomLow, 700, 780, 900} {
		r.tt.Resize(snapWidth, height)
		inView("in a window that is this high", height)
		if gone := r.app.cards.squeezed.Peek(); len(gone) == 0 || slices.Contains(gone, cards[0].Name) && height > 700 {
			t.Errorf("at %v the cards that give way are %q", height, gone)
		}
	}
	last := cards[slices.IndexFunc(cards, named(cardCost))]
	r.tt.Resize(snapWidth, 780)
	settle(r.tt)
	if !r.app.cards.isSqueezed(last.Name) {
		t.Fatal("the card is open already")
	}
	if err := r.tt.RightClick("Cost card"); err != nil {
		t.Fatal(err)
	}
	r.tt.Key(0, sizeKeys[cardLarge])
	inView("with a card made large", 780)
	if r.app.cards.isSqueezed(last.Name) {
		t.Error("the card that was made large does not open")
	}
	r.tt.Resize(snapWidth, 2400)
	settle(r.tt)
	if gone := r.app.cards.squeezed.Peek(); len(gone) != 0 {
		t.Errorf("in a high window %q still give way", gone)
	}
}

// The conversation zoomed to 150%: the sidebar folded and the progress card
// as one line, so that the conversation keeps its room; and Settings zoomed
// to 200%, with the list of pages narrowed to its names.
func TestSnapshotZoomed(t *testing.T) {
	a, cv := sampleConversation(t, nil)
	for _, it := range cv.live.Peek().Items() {
		if it.Tool != nil && it.Tool.ToolID == contract.ToolBash {
			cv.open.Add(it.ID)
		}
	}
	p := a.prefs.Peek()
	p.Zoom = 1.5
	a.prefs.Set(p)
	snap(t, "conversation-zoomed", snapWidth, snapHeight, a.View)
	s := settingsApp(pageAppearance, new([]string), new([]string))
	p = s.prefs.Peek()
	p.Zoom = 2
	s.prefs.Set(p)
	snap(t, "settings-zoomed", snapWidth, snapHeight, s.View)
}

// Settings make room in a zoomed window: the list of pages narrows to its
// names, so that every segment of a control shows whole on the page.
func TestSettingsMakeRoom(t *testing.T) {
	for _, z := range []float32{1, 1.75, 2} {
		a := settingsApp(pageAppearance, new([]string), new([]string))
		p := a.prefs.Peek()
		p.Zoom = z
		a.prefs.Set(p)
		tt := ui.NewTester(a.View, snapWidth, snapHeight)
		settle(tt)
		for _, label := range []string{"Dark", "Large"} {
			at, ok := tt.Find(label)
			if !ok || at.X+at.W > snapWidth-settingsPad*z {
				t.Errorf("at %v%% %q is at %v, %v, want it whole on the page", z*100, label, at, ok)
			}
		}
	}
}

// The smallest window grows with the zoom, so that Stop stays in reach beside
// the Overview at every zoom.
func TestStopIsInReachAtEveryZoom(t *testing.T) {
	a, _ := sampleConversation(t, func(e core.Event) bool {
		s, ok := e.(core.ToolStarted)
		return ok && string(s.CallID) == "c2"
	})
	var width, height int
	a.room.setMinSize = func(w, h int) { width, height = w, h }
	tt := ui.NewTester(a.View, minWidth, minHeight)
	a.ToggleOverview()
	for _, zoom := range []float32{0.8, 1.25, 1.5, 1.75, 2, 1} {
		a.room.zoomTo(zoom)
		settle(tt)
		if w, h := a.MinSize(); width != w || height != h {
			t.Fatalf("at %v the window is told %d by %d, want %d by %d", zoom, width, height, w, h)
		}
		tt.Resize(float32(width), float32(height))
		settle(tt)
		if _, ok := tt.Find("Context card"); !ok {
			t.Errorf("at %v the Overview does not show", zoom)
		}
		stop, ok := tt.AccessNamed("Stop")
		// The bounds are in points of the window, and the panes in zoomed ones.
		right := (a.windowWidth() - overviewWidth) * zoom
		if b := stop.Bounds; !ok || b.X < 0 || b.X+b.W > right || b.Y+b.H > float32(height) {
			t.Errorf("at %v Stop stands at %+v, past %v", zoom, b, right)
		}
	}
	if width != minWidth {
		t.Errorf("at its own size the window gets no smaller than %d", width)
	}
}

// While a task runs, Stop stays in the window and no pane covers it, whichever
// side panes the person opens and in whichever order. Where both do not fit,
// the one asked for last shows, and the other is back once it goes.
func TestTheSidePanesTakeTurns(t *testing.T) {
	a, _ := sampleConversation(t, func(e core.Event) bool {
		s, ok := e.(core.ToolStarted)
		return ok && string(s.CallID) == "c2"
	})
	tt := ui.NewTester(a.View, 640, 480)
	shows := func(why string, side, over bool) {
		t.Helper()
		settle(tt)
		_, sideSeen := tt.Find("New conversation")
		_, overSeen := tt.Find("Context card")
		if sideSeen != side || overSeen != over {
			t.Errorf("%s: the sidebar shows %v and the Overview %v, want %v and %v", why, sideSeen, overSeen, side, over)
		}
		stop, ok := tt.AccessNamed("Stop")
		if !ok {
			t.Fatalf("%s: no Stop in %q", why, tt.Texts())
		}
		right := a.windowWidth()
		if over {
			right -= overviewWidth
		}
		if b := stop.Bounds; b.X < 0 || b.X+b.W > right || b.Y+b.H > a.root.LayoutBounds().H {
			t.Errorf("%s: Stop stands at %+v, past %v", why, b, right)
		}
	}
	shows("at the smallest window", false, false)
	a.ToggleOverview()
	shows("with the Overview", false, true)
	a.ToggleSidebar()
	shows("with the sidebar asked for", true, false)
	a.ToggleOverview()
	shows("with the Overview asked for again", false, true)
	a.ToggleSidebar()
	a.ToggleSidebar()
	shows("once the sidebar goes", false, true)
	a.ToggleSidebar()
	tt.Resize(sidebarWidth+1+roomLeast+1+overviewWidth, 480)
	shows("with room for both", true, true)
	tt.Resize(1300, 780)
	shows("in a wide window", true, true)
}

// The sidebar can be reopened even at minimum width. A taller viewport
// lets the test inspect the same columns without scrolling past providers.
func TestSettingsWithTheSidebarOpen(t *testing.T) {
	for _, c := range roomCases {
		t.Run(c.name, func(t *testing.T) {
			c.height = modelsSnapHeight * c.zoom
			a := modelsApp(sampleHeld)
			r := &rig{t: t, app: a, tt: ui.NewTester(a.View, c.width, c.height)}
			r.room(c)
			left, right := c.pane(rowStart)
			check := func(names ...string) {
				t.Helper()
				for _, name := range names {
					at, ok := r.tt.AccessNamed(name)
					if !ok {
						t.Errorf("missing %s", name)
						continue
					}
					shownWhole(t, name, at, left, right)
				}
			}
			check("Search the models", "Offer Sonnet 5.5")
			name := boxOf(t, r.tt, "Sonnet 5.5")
			sw, _ := r.tt.AccessNamed("Offer Sonnet 5.5")
			if name.W < textWidth("Sonnet 5.5", sizeUI)*c.zoom-1 || name.Y > sw.Bounds.Y+sw.Bounds.H || name.Y+name.H < sw.Bounds.Y {
				t.Errorf("model name %v no longer fits beside the switch %v", name, sw.Bounds)
			}
			for _, v := range []string{"250k", "300k", "Nearly full"} {
				if b := boxOf(t, r.tt, v); b.W == 0 || b.X+b.W > right {
					t.Errorf("%s lies at %v", v, b)
				}
			}
			a.panes.showPage(pageAppearance)
			settle(r.tt)
			check("Dark", "Large", "Wrap", "Verbose")
		})
	}
}

// In a narrow footer the tooltip still names the plan, leaving the
// available space for the actual model name.
func TestPlanKeepsTheModelReadable(t *testing.T) {
	for _, running := range []bool{false, true} {
		r := newRig(t)
		if running {
			r.running()
			r.tt.Type("next")
			r.tt.Resize(800, 600)
		} else {
			r.tt.Resize(minWidth, minHeight)
			r.app.ToggleOverview()
		}
		const id = contract.ProviderChatGPT + "/one"
		const name = "GPT-6 Codex"
		c := r.app.catalog.Peek()
		c.DefaultModel = id
		c.Providers = []contract.ProviderInfo{{ID: contract.ProviderChatGPT, Name: "ChatGPT", Connected: true}}
		c.Models = []contract.ModelInfo{{ID: id, Provider: "ChatGPT", Name: name, Efforts: sampleEfforts}}
		r.app.catalog.hear(c)
		r.app.picker.pickedEffort.Set("xhigh")
		settle(r.tt)
		if model := boxOf(t, r.tt, name); model.W < textWidth(name, sizeUI)-1 || r.shows(lineOnPlan) || r.app.picker.modelTip() != name+" · "+lineOnPlan {
			t.Errorf("running=%v model %v, tooltip %q", running, model, r.app.picker.modelTip())
		}
	}
}

// A hover reveals Make default without moving the switch or the model below it.
func TestModelControlsStayStillOnHover(t *testing.T) {
	a := modelsApp(sampleHeld)
	tt := ui.NewTester(a.View, minWidth, modelsSnapHeight)
	settle(tt)
	a.ToggleSidebar()
	settle(tt)
	positions := func() [2]ui.Rect {
		return [2]ui.Rect{boxOf(t, tt, "Offer Haiku 5.5"), boxOf(t, tt, "Sonnet 5.5")}
	}
	before := positions()
	if err := tt.Hover("Haiku 5.5"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if after := positions(); before != after || !tt.HasText("Make default") {
		t.Errorf("hover moved %v to %v, Make default visible %v", before, after, tt.HasText("Make default"))
	}
}
