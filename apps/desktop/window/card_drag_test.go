package window

import (
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// cardFar is a step of the pointer that starts a drag.
const cardFar = 12

// at is a point inside a card, past its left padding and dy under its top.
func (r *cardRig) at(label string, dy float32) ui.Point {
	r.t.Helper()
	box := r.cardBox(label)
	return ui.Point{X: box.X + cardPadX, Y: box.Y + dy}
}

// hold presses a card and takes it to a point, where the pointer still holds
// it.
func (r *cardRig) hold(label string, to ui.Point) {
	r.t.Helper()
	from := r.at(label, cardPadY)
	r.tt.MoveTo(from)
	r.tt.Press(from, 0)
	r.tt.MoveTo(ui.Point{X: from.X, Y: from.Y + cardFar})
	settle(r.tt)
	r.tt.MoveTo(to)
	settle(r.tt)
	// The place the card is over is laid out now.
	r.tt.MoveTo(ui.Point{X: to.X, Y: to.Y + 1})
	settle(r.tt)
}

// drop takes a card to a point and lets it go there.
func (r *cardRig) drop(label string, to ui.Point) {
	r.t.Helper()
	r.hold(label, to)
	r.tt.Release(to)
	settle(r.tt)
}

// dragged are the cards these tests drag: the Context and the progress, and not
// the cards that stand after them.
func dragged(cards []CardPref) []CardPref {
	return slices.DeleteFunc(slices.Clone(cards), func(c CardPref) bool { return c.Name != cardContext && c.Name != cardProgress })
}

// rests checks that no card is up and that the dragged ones stand as want
// says.
func (r *cardRig) rests(want ...CardPref) {
	r.t.Helper()
	if up := r.app.lift.name.Peek(); up != "" {
		r.t.Errorf("the card %s is still up", up)
	}
	if got := dragged(r.app.prefs.Peek().layout()); !reflect.DeepEqual(got, want) {
		r.t.Errorf("the cards stand as %v, want %v", got, want)
	}
}

// overTalk is a point over the conversation.
var overTalk = ui.Point{X: 600, Y: 300}

// A dragged card takes the place it is dropped in, among the cards there, and
// the window keeps it. A medium one is one line over the composer.
func TestDragACard(t *testing.T) {
	r := newCardRig(t)
	r.putBoth(placeSidebar, cardMedium)
	r.drop("Progress card", r.at("Context card", 0))
	r.rests(CardPref{cardProgress, placeSidebar, cardMedium}, CardPref{cardContext, placeSidebar, cardMedium})
	r.drop("Context card", overTalk)
	if r.app.panes.shown() == paneInspection {
		t.Fatal("dragging opened the Context view")
	}
	want := []CardPref{{cardContext, placeComposer, cardSmall}, {cardProgress, placeSidebar, cardMedium}}
	r.rests(want...)
	if got := dragged(loadPrefs(r.app.prefs.path).Cards); !reflect.DeepEqual(got, want) {
		t.Errorf("kept %v, want %v", got, want)
	}
}

// A card is dragged by the list in it too, with more steps than it shows.
func TestDragACardByItsList(t *testing.T) {
	k := newTalk(t)
	k.tt.Resize(snapWidth+overviewWidth, snapHeight)
	k.asks("A long task")
	k.reports(stepsShown+2, 1)
	k.app.room.overviewShown.Set(true)
	k.rest()
	r := &cardRig{t, k.app, k.tt}
	from := r.at("Progress card", cardHead+2*stepRow)
	to := ui.Point{X: snapWidth + overviewWidth/2, Y: overTalk.Y}
	k.tt.Press(from, 0)
	for _, at := range []ui.Point{{X: from.X + cardFar, Y: from.Y}, to, {X: to.X, Y: to.Y + 1}} {
		k.tt.MoveTo(at)
		k.rest()
	}
	k.tt.Release(to)
	k.rest()
	if got := k.app.prefs.Peek().card(cardProgress).Place; got != placeSidebar {
		t.Errorf("the card stands in %s", got)
	}
}

// A finished progress is carried as the header it was picked up as, and takes the
// look it has where it lands: every step in the sidebar, its header over the
// composer. The size the person gave it stays.
func TestDragAFinishedProgress(t *testing.T) {
	k := newTalk(t)
	k.tt.Resize(snapWidth+overviewWidth, snapHeight)
	k.asks("A task")
	k.app.room.overviewShown.Set(true)
	k.reports(4, 4)
	r := &cardRig{t, k.app, k.tt}
	// The card on the pointer and the one that is clear in its spot each say
	// what they show.
	says := func(when string, headers, lists int) {
		t.Helper()
		if gotHeaders, gotLists := r.count("All steps complete"), r.count("Step 1"); gotHeaders != headers || gotLists != lists {
			t.Errorf("%s: %d headers and %d lists, want %d and %d", when, gotHeaders, gotLists, headers, lists)
		}
	}
	start := r.cardBox("Progress card")
	if field := k.app.lift.fields[placeComposer].LayoutBounds(); start.H != headerTall || start.W != field.W {
		t.Errorf("the finished card stands at %v in %v", start, field)
	}
	over := ui.Point{X: snapWidth + overviewWidth/2, Y: overTalk.Y}
	says("at rest", 1, 0)
	r.hold("Progress card", overTalk)
	says("carried over the conversation", 2, 0)
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Advance(midway)
	says("on its way back", 2, 0)
	r.tt.Release(overTalk)
	settle(r.tt)
	r.rests(CardPref{cardContext, placeSidebar, cardLarge}, CardPref{cardProgress, placeComposer, cardLarge})

	r.hold("Progress card", over)
	says("carried over the sidebar", 1, 1)
	r.tt.Release(over)
	settle(r.tt)
	says("in the sidebar", 0, 1)
	r.hold("Progress card", overTalk)
	says("carried from the sidebar", 1, 1)
	r.tt.Release(overTalk)
	r.tt.Advance(fadeTime + frameStep)
	if r.app.lift.name.Peek() == "" {
		t.Fatal("the card landed already")
	}
	says("landing over the composer", 2, 0)
	settle(r.tt)
	says("back over the composer", 1, 0)
	if got := r.cardBox("Progress card"); got != start {
		t.Errorf("back over the composer the card stands at %v, want %v", got, start)
	}
	if got, want := r.app.prefs.Peek().card(cardProgress), (CardPref{cardProgress, placeComposer, cardLarge}); got != want {
		t.Errorf("the card is kept as %v, want %v", got, want)
	}
}

// A progress with steps to do looks the same in both places, so that nothing in
// the card on the pointer changes as it lands in the other one.
func TestAProgressLandsAsItIsCarried(t *testing.T) {
	k := newTalk(t)
	k.tt.Resize(snapWidth+overviewWidth, snapHeight)
	k.asks("A task")
	k.app.room.overviewShown.Set(true)
	k.reports(4, 1)
	r := &cardRig{t, k.app, k.tt}
	over := ui.Point{X: snapWidth + overviewWidth/2, Y: overTalk.Y}
	r.hold("Progress card", over)
	look := func() CardPref { return ui.Untrack(func() CardPref { return r.app.lift.lookFrom(r.app.lift.first) }) }
	carried := look()
	r.tt.Release(over)
	r.tt.Advance(frameStep)
	if !r.app.lift.landing.Peek() {
		t.Fatal("the card is not on its way down")
	}
	if got := look(); got != carried {
		t.Errorf("the card lands as %v, and was carried as %v", got, carried)
	}
	settle(r.tt)
	r.rests(CardPref{cardContext, placeSidebar, cardLarge}, CardPref{cardProgress, placeSidebar, cardLarge})
}

// A card that passes over the conversation and comes back to the sidebar
// keeps its size.
func TestADragOverTheConversationAndBack(t *testing.T) {
	r := newCardRig(t)
	r.putBoth(placeSidebar, cardMedium)
	back := r.at("Context card", cardPadY)
	r.hold("Context card", overTalk)
	r.tt.MoveTo(back)
	settle(r.tt)
	r.tt.Release(back)
	settle(r.tt)
	r.rests(CardPref{cardContext, placeSidebar, cardMedium}, CardPref{cardProgress, placeSidebar, cardMedium})
}

// A card is dropped at once where the person asked for less motion.
func TestDragWithLessMotion(t *testing.T) {
	r := newCardRig(t)
	r.putBoth(placeSidebar, cardMedium)
	r.tt.SetReduceMotion(true)
	r.drop("Context card", overTalk)
	r.rests(CardPref{cardContext, placeComposer, cardSmall}, CardPref{cardProgress, placeSidebar, cardMedium})
}

// A drag that Escape ends, or that is let go before the window drew a frame
// of it, leaves every card where it stood, and in view.
func TestADragThatEndsEarly(t *testing.T) {
	for name, drag := range map[string]func(*cardRig){
		"Escape": func(r *cardRig) {
			r.hold("Context card", overTalk)
			r.tt.Key(0, ui.KeyEscape)
			r.tt.Release(overTalk)
		},
		"a flick": func(r *cardRig) {
			from := r.at("Context card", cardPadY)
			r.tt.Drag(from, ui.Point{X: from.X, Y: from.Y + cardFar})
		},
		"out of the window": func(r *cardRig) {
			r.hold("Context card", overTalk)
			out := ui.Point{X: overTalk.X, Y: -cardFar}
			r.tt.MoveTo(out)
			r.tt.Release(out)
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCardRig(t)
			r.putBoth(placeSidebar, cardMedium)
			drag(r)
			settle(r.tt)
			r.rests(CardPref{cardContext, placeSidebar, cardMedium}, CardPref{cardProgress, placeSidebar, cardMedium})
		})
	}
}

// A card near the window's right edge opens a sidebar that does not show,
// which stays open when the card is dropped there and closes when it is not.
func TestADragOpensTheSidebar(t *testing.T) {
	edge := ui.Point{X: snapWidth + overviewWidth - cardFar, Y: overTalk.Y}
	for name, c := range map[string]struct {
		end   func(*cardRig)
		shown bool
	}{
		"dropped there": {func(r *cardRig) { r.tt.Release(edge) }, true},
		"less motion":   {func(r *cardRig) { r.tt.SetReduceMotion(true); r.tt.Release(edge) }, true},
		"Escape":        {func(r *cardRig) { r.tt.Key(0, ui.KeyEscape); r.tt.Release(edge) }, false},
		"dropped back":  {func(r *cardRig) { r.tt.MoveTo(overTalk); settle(r.tt); r.tt.Release(overTalk) }, false},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCardRig(t)
			r.putBoth(placeComposer, cardLarge)
			r.app.room.overviewShown.Set(false)
			settle(r.tt)
			r.hold("Context card", edge)
			if !r.app.room.overviewShown.Peek() {
				t.Fatal("the sidebar did not open")
			}
			c.end(r)
			settle(r.tt)
			if got := r.app.room.overviewShown.Peek(); got != c.shown {
				t.Errorf("the sidebar shows: %v, want %v", got, c.shown)
			}
			if got := r.app.prefs.Peek().card(cardContext).Place == placeSidebar; got != c.shown {
				t.Errorf("the card stands in the sidebar: %v, want %v", got, c.shown)
			}
			if up := r.app.lift.name.Peek(); up != "" {
				t.Errorf("the card %s is still up", up)
			}
		})
	}
}

// A conversation that is left while a card is up takes the card down.
func TestADragAcrossConversations(t *testing.T) {
	r := newCardRig(t)
	r.putBoth(placeSidebar, cardMedium)
	r.hold("Context card", overTalk)
	r.app.startNew()
	settle(r.tt)
	r.tt.MoveTo(ui.Point{X: overTalk.X + cardFar, Y: overTalk.Y})
	settle(r.tt)
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Release(overTalk)
	settle(r.tt)
	r.rests(CardPref{cardContext, placeSidebar, cardMedium}, CardPref{cardProgress, placeSidebar, cardMedium})
}

// Drag to the nearest preset in the sidebar. Above the composer drag a
// short way either side of the grip without leaving the window.
func TestResizeACard(t *testing.T) {
	for _, place := range cardPlaces {
		r := newCardRig(t)
		if place == placeComposer {
			r.tt.Resize(snapWidth+overviewWidth, roomLow+10)
			r.put(place, cardLarge)
		} else {
			r.putBoth(place, cardLarge)
		}
		for _, size := range cardSizes[place] {
			card := r.app.lift.cells[cardContext].LayoutBounds()
			from := ui.Point{X: card.X + card.W - cornerSize/2, Y: card.Y + card.H - cornerSize/2}
			cards := r.app.prefs.Peek().layout()
			cards[0].Size = size
			to := r.app.lift.cornerAt(cards, cards[0])
			if place == placeComposer {
				to = from
				delta := float32(2 * cornerSize)
				if size == cardSmall {
					delta = -delta
				}
				to.X += delta
				to.Y += delta
				if to.Y > roomLow+10 || to.Y < 0 || to.X > snapWidth+overviewWidth || to.X < 0 {
					t.Fatalf("resize target outside the window: %v", to)
				}
			}
			r.tt.Press(from, 0)
			r.tt.MoveTo(to)
			r.tt.Release(to)
			settle(r.tt)
			if got := r.app.prefs.Peek().card(cardContext); got != cards[0] {
				t.Errorf("the card is %v, want %v", got, cards[0])
			}
			if r.app.panes.shown() == paneInspection {
				t.Error("resizing opened the Context view")
			}
		}
	}
}
