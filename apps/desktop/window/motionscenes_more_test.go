package window

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// moreScenes are the motions of the window beyond a conversation and the
// composer: the cards, the panels, what is handed over, and the marks.
func moreScenes() []scene {
	return []scene{
		{name: "message-glides", make: messageGlidesScene},
		{name: "jump-pill", make: jumpPillScene},
		{name: "message-bar", make: messageBarScene},
		{name: "card-size", make: cardSizeScene},
		{name: "card-drag", make: cardDragScene},
		{name: "attach-fade", make: attachFadeScene},
		{name: "selector-panel", make: selectorPanelScene},
		{name: "outline-panel", make: outlinePanelScene},
		{name: "greeting", make: greetingScene},
		{name: "segment-thumb", make: segmentThumbScene},
		{name: "side-mark-pulse", make: sideMarkPulseScene, lasts: markPeriod},
		{name: "side-card-fade", make: sideCardFadeScene},
	}
}

// beside is the conversation of a window that keeps its sidebar, to a height.
func beside(h float32) ui.Rect {
	return ui.Rect{X: sidebarWidth, W: rigWidth - sidebarWidth, H: h}
}

// messageGlidesScene sends a second message in a conversation whose Run
// ended, and it glides to the top of the view.
func messageGlidesScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	k := newTalk(t)
	k.asks("First question")
	k.says("First answer", 3)
	return k.tt, beside(shortHeight), func(func(int)) { k.arrives("Second question") }
}

// jumpPillScene scrolls up from the end of a conversation, which shows the
// pill that jumps to the end, and then jumps.
func jumpPillScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newRig(t)
	r.tt.Resize(rigWidth, shortHeight)
	r.sampleUntil(lastToolResult)
	r.tt.Advance(ended)
	return r.tt, beside(shortHeight), func(roll func(int)) {
		r.tt.Scroll(ui.Point{X: rigWidth/2 + sidebarWidth/2, Y: headerHeight + scrollUp}, 0, -scrollUp)
		roll(45)
		r.tt.Key(ui.Cmd, ui.KeyDown)
	}
}

// messageBarScene points at a message, which shows its bar, and leaves it.
func messageBarScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	c := newChat(t)
	c.say("Sort my downloads folder by type", "Done. Pictures, documents and installers each have a folder of their own.")
	c.say("Now split each folder by month", "Each folder is split by month now.")
	r := c.r
	settle(r.tt)
	return r.tt, beside(rigHeight / 3), func(roll func(int)) {
		if err := r.tt.Hover("Now split each folder by month"); err != nil {
			t.Fatal(err)
		}
		roll(40)
		r.tt.MoveTo(ui.Point{X: rigWidth - 20, Y: rigHeight - 20})
	}
}

// cardSizeScene takes the card over the composer to a large size, and back.
func cardSizeScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newCardRig(t)
	r.putBoth(placeComposer, cardSmall)
	return r.tt, ui.Rect{X: 340, Y: snapHeight - 340, W: 740, H: 340}, func(roll func(int)) {
		r.app.cards.setCard(CardPref{Name: cardContext, Place: placeComposer, Size: cardLarge})
		roll(50)
		r.app.cards.setCard(CardPref{Name: cardContext, Place: placeComposer, Size: cardSmall})
	}
}

// cardDragScene drags the Context card of the sidebar over the Progress card,
// which makes room for it, and drops it there.
func cardDragScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newCardRig(t)
	r.putBoth(placeSidebar, cardMedium)
	from := r.at("Context card", cardPadY)
	to := r.at("Progress card", cardPadY+cardFar)
	cut := ui.Rect{X: snapWidth, W: overviewWidth, H: 250}
	return r.tt, cut, func(roll func(int)) {
		r.tt.MoveTo(from)
		r.tt.Press(from, 0)
		r.tt.MoveTo(ui.Point{X: from.X, Y: from.Y + cardFar})
		roll(20)
		r.tt.MoveTo(to)
		roll(40)
		r.tt.Release(to)
	}
}

// composerCut is the greeting, the composer and what hangs under it, in the
// conversation of a new window.
var composerCut = ui.Rect{X: sidebarWidth, Y: 200, W: rigWidth - sidebarWidth, H: 280}

// attachFadeScene drags a picture and a note over the window, and drops them
// on the composer: the ring and its pill come, then the tiles, their names
// and the picture, which is made a moment later.
func attachFadeScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newRig(t)
	dir := t.TempDir()
	photo, note := filepath.Join(dir, "photo.png"), filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(photo, pngOf(t, 120, 80, teal), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(note, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	over := ui.Point{X: rigWidth / 2, Y: rigHeight / 4}
	cut := composerCut
	return r.tt, cut, func(roll func(int)) {
		if !r.tt.DragFiles(over) {
			t.Fatal("the conversation takes no files")
		}
		roll(25)
		r.tt.DropFiles(over, photo, note)
		roll(6)
		r.pump("the picture is made", func() bool {
			held := r.app.thumbs.made
			return len(held) > 0 && !slices.ContainsFunc(slices.Collect(maps.Values(held)), func(p *ui.Signal[ui.ImageSource]) bool { return p.Peek() == nil })
		})
		roll(40)
	}
}

// selectorPanelScene opens the model selector and picks the second model,
// which closes the panel and takes the effort away.
func selectorPanelScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newRig(t)
	_, label := r.app.picker.modelLabel()
	return r.tt, composerCut, func(roll func(int)) {
		if err := r.tt.Click(label); err != nil {
			t.Fatal(err)
		}
		roll(45)
		r.tt.Key(0, ui.KeyDown)
		roll(10)
		r.tt.Key(0, ui.KeyEnter)
	}
}

// outlinePanelScene rests the pointer on the lines of the outline, which
// opens the list of the messages, moves it down the lines, and leaves.
func outlinePanelScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	k := newOutline(t, 6)
	lines, ok := k.tt.Find("Messages")
	if !ok {
		t.Fatalf("no outline: %q", k.tt.Texts())
	}
	mid := lines.Y + lines.H/2
	tall := float32(outlineRows)*menuRow + 2*panelPad + 40
	cut := ui.Rect{X: lines.X - 20, Y: mid - tall/2, W: outlineWidth + panelGap + controlHeight + 40, H: tall}
	return k.tt, cut, func(roll func(int)) {
		k.tt.MoveTo(lines.Center())
		roll(40)
		k.tt.MoveTo(ui.Point{X: lines.X + lines.W/2, Y: lines.Y + tickPitch*3.5})
		roll(25)
		k.tt.MoveTo(ui.Point{X: snapWidth - 1, Y: 1})
	}
}

// greetingScene opens a new conversation, whose greeting is typed letter by
// letter.
func greetingScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	k := newTalk(t)
	k.tt.Resize(rigWidth, rigHeight)
	k.rest()
	k.app.greetings.left = []int{0}
	return k.tt, ui.Rect{X: sidebarWidth, Y: 170, W: rigWidth - sidebarWidth, H: 240}, func(func(int)) { k.app.startNew() }
}

// segmentThumbScene picks Verbose in the segmented control of the tool calls
// on the Appearance page, and then Brief: the thumb slides to each.
func segmentThumbScene(t *testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	t.Helper()
	r := newRig(t)
	r.app.panes.settingsShown.Set(true)
	r.app.panes.settingsPage.Set(pageAppearance)
	settle(r.tt)
	first, ok := r.tt.Find("Brief")
	last, found := r.tt.Find("Verbose")
	if !ok || !found {
		t.Fatalf("the page shows no tool calls control: %q", r.tt.Texts())
	}
	cut := ui.Rect{X: first.X - 24, Y: first.Y - 24, W: last.X + last.W - first.X + 48, H: first.H + 48}
	return r.tt, cut, func(roll func(int)) {
		if err := r.tt.Click("Verbose"); err != nil {
			t.Fatal(err)
		}
		roll(40)
		if err := r.tt.Click("Brief"); err != nil {
			t.Fatal(err)
		}
	}
}

// sideCut is the top of a sidebar that stands alone in its window.
var sideCut = ui.Rect{W: sidebarWidth + 1, H: 260}

// sideTalks is two conversations in the sidebar, the first of which the
// scenes change, with the second one open.
func sideTalks(first contract.SessionInfo) (*App, *ui.Tester) {
	first.ID, first.Title, first.UpdatedAt = "s", "Sort the invoices", fixedNow
	a := sideApp([]contract.SessionInfo{first, {ID: "t", Title: "Fix the login page", UpdatedAt: fixedNow.Add(-time.Hour)}}, tracking())
	a.convs.selected.Set("t")
	tt := ui.NewTester(a.View, sideSnapWidth, sideSnapHeight)
	settle(tt)
	return a, tt
}

// sideMarkPulseScene shows the moving arcs of a running conversation.
func sideMarkPulseScene(*testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	_, tt := sideTalks(contract.SessionInfo{Running: true})
	return tt, ui.Rect{Y: 100, W: sidebarWidth + 1, H: 110}, func(func(int)) {}
}

// sideCardFadeScene changes the state of a conversation from idle to done,
// to running and back to idle: the ground of its card fades to the color of
// each.
func sideCardFadeScene(*testing.T) (*ui.Tester, ui.Rect, func(func(int))) {
	a, tt := sideTalks(contract.SessionInfo{})
	state := func(running bool, last *contract.LastRun) {
		list := slices.Clone(a.convs.sessions.Peek())
		list[0].Running, list[0].Last = running, last
		a.convs.sessions.hear(list)
	}
	return tt, sideCut, func(roll func(int)) {
		state(false, lastRun("completed", time.Minute))
		roll(40)
		state(true, nil)
		roll(40)
		state(false, nil)
	}
}
