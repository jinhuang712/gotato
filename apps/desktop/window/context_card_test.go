package window

import (
	"image"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// cardRig is the priced conversation in a window with the sidebar open, its
// preferences kept in a file, and a model whose window it fills to a quarter.
type cardRig struct {
	t   *testing.T
	app *App
	tt  *ui.Tester
}

// viewRig is the App in a window of the size with the view of the card open.
func viewRig(t *testing.T, a *App, card string, width, height float32) *cardRig {
	t.Helper()
	r := &cardRig{t, a, ui.NewTester(a.View, width, height)}
	a.panes.showInspection(inspectionTarget{card: card})
	settle(r.tt)
	return r
}

func newCardRig(t *testing.T) *cardRig {
	t.Helper()
	a, cv := pricedApp(t)
	setCatalogModels(a, func(models []contract.ModelInfo) []contract.ModelInfo {
		for i := range models {
			models[i].WindowTokens = 4 * cv.live.Peek().Context().TotalTokens
		}
		return models
	})
	a.prefs.path = filepath.Join(t.TempDir(), "window.json")
	a.room.overviewShown.Set(true)
	r := &cardRig{t, a, ui.NewTester(a.View, snapWidth+overviewWidth, snapHeight)}
	settle(r.tt)
	return r
}

// put gives the card of the Context a place and a size.
func (r *cardRig) put(place, size string) {
	r.app.cards.setCard(CardPref{Name: cardContext, Place: place, Size: size})
	settle(r.tt)
}

// pick takes an item of the card's menu.
func (r *cardRig) pick(item string) {
	r.t.Helper()
	if err := r.tt.RightClick("Context card"); err != nil {
		r.t.Fatalf("%v: %q", err, r.tt.Texts())
	}
	r.tt.Frame()
	if err := r.tt.Click(item); err != nil {
		r.t.Fatalf("%v: %q", err, r.tt.Texts())
	}
	settle(r.tt)
}

func (r *cardRig) shows(text string) bool { return slices.Contains(r.tt.Texts(), text) }

// box is where the card of the Context stands.
func (r *cardRig) box() ui.Rect {
	r.t.Helper()
	return r.cardBox("Context card")
}

// The card of the Context shows one figure when small, and the parts of the
// request when large, in both places.
func TestContextCardSizes(t *testing.T) {
	r := newCardRig(t)
	now := contextNow{r.app.convs.current().live.Peek().Context(), r.app.picker.windowTokens()}
	figure, of := now.figure()
	for _, place := range cardPlaces {
		for _, size := range cardSizes[place] {
			r.put(place, size)
			whole := figure + " " + of
			if size == cardSmall && place == placeSidebar {
				whole = figure
			}
			if !r.shows(whole) {
				t.Errorf("%s, %s: %q does not show: %q", place, size, whole, r.tt.Texts())
			}
			if got, want := r.shows("Tool results"), size == cardLarge; got != want {
				t.Errorf("%s, %s: the parts show: %v, want %v", place, size, got, want)
			}
		}
	}
}

// A larger size is never lower than a smaller one over the composer, and a
// small card is half as wide as the others in the sidebar.
func TestContextCardMeasures(t *testing.T) {
	r := newCardRig(t)
	r.put(placeSidebar, cardSmall)
	if got := r.box(); got.W != cardHalf || got.H != cardLow {
		t.Errorf("a small card is %v by %v", got.W, got.H)
	}
	r.put(placeSidebar, cardMedium)
	if got := r.box(); got.W != overviewWidth-2*overviewPad {
		t.Errorf("a medium card is %v wide", got.W)
	}
	last := float32(0)
	for _, size := range cardSizes[placeComposer] {
		r.put(placeComposer, size)
		if got := r.box(); got.H <= last {
			t.Errorf("a %s card over the composer is %v high, and the one before it %v", size, got.H, last)
		} else {
			last = got.H
		}
	}
}

// The card's menu gives it another size and place, which are kept. Over the
// composer a medium card is one line and has no medium size; it opens the
// sidebar as it goes back there.
func TestContextCardMenu(t *testing.T) {
	r := newCardRig(t)
	r.pick("Medium")
	r.pick("Show as composer tag")
	want := []CardPref{
		{cardContext, placeComposer, cardSmall}, {cardProgress, placeComposer, cardLarge},
		{cardFiles, placeSidebar, cardLarge}, {cardTasks, placeSidebar, cardLarge},
		{cardCost, placeSidebar, cardSmall}, {cardCache, placeSidebar, cardSmall}, {cardSpeed, placeSidebar, cardSmall}, {cardTokens, placeSidebar, cardSmall},
		{cardExtensions, placeSidebar, cardSmall}, {cardSources, placeSidebar, cardSmall}, {cardMCP, placeSidebar, cardMedium},
	}
	if got := loadPrefs(r.app.prefs.path).Cards; !reflect.DeepEqual(got, want) {
		t.Fatalf("kept %+v, want %+v", got, want)
	}
	if err := r.tt.RightClick("Context card"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if r.shows("Medium") || !r.shows("Composer card") || !r.tt.Checked("Composer tag") {
		t.Errorf("the menu over the composer offers %q", r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	r.app.room.overviewShown.Set(false)
	settle(r.tt)
	r.pick("Show as panel card")
	if !r.app.room.overviewShown.Peek() {
		t.Error("the card went to a sidebar that does not show")
	}
}

// Every size opens the Context view in one click.
func TestContextCardOpensContext(t *testing.T) {
	for _, place := range cardPlaces {
		for _, size := range cardSizes[place] {
			r := newCardRig(t)
			r.put(place, size)
			if err := r.tt.Click("Context card"); err != nil {
				t.Fatal(err)
			}
			settle(r.tt)
			if r.app.panes.shown() != paneInspection {
				t.Errorf("%s, %s: the Context view did not open", place, size)
			}
		}
	}
}

// Even on one line the arrow opens the view without hitting the resize grip.
func TestContextCardArrowOverComposer(t *testing.T) {
	r := newCardRig(t)
	r.put(placeComposer, cardSmall)
	box := r.box()
	arrow := ui.Point{X: box.X + box.W - 1 - cornerSize - iconSize/2, Y: box.Y + box.H/2}
	r.tt.MoveTo(arrow)
	settle(r.tt)
	r.tt.ClickAt(arrow)
	settle(r.tt)
	if r.app.panes.shown() != paneInspection {
		t.Error("the arrow did not open the Context view")
	}
}

func TestContextCardKeyboard(t *testing.T) {
	r := newCardRig(t)
	if err := r.tt.Focus("Context card"); err != nil {
		t.Fatal(err)
	}
	r.tt.Key(0, ui.KeyEnter)
	settle(r.tt)
	if r.app.panes.shown() != paneInspection {
		t.Error("Enter did not open the Context view")
	}
}

func TestHeldPartsByTokens(t *testing.T) {
	ctx := timeline.Context{SystemTokens: 3, ToolDefsTokens: 8, HistoryTokens: 8, ToolResultsTokens: 20}
	if got, want := heldParts(ctx), []partKind{partResults, partTools, partConversation, partInstructions}; !slices.Equal(got, want) {
		t.Errorf("parts in order %v, want %v", got, want)
	}
}

// A card kept with a place or a size the window does not know stands where it
// does by default.
func TestUnknownCardPrefsAreLeftOut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	for _, kept := range []CardPref{{cardContext, "moon", cardSmall}, {cardContext, placeComposer, "huge"}} {
		if err := savePrefs(path, Prefs{Cards: []CardPref{kept}}); err != nil {
			t.Fatal(err)
		}
		if got, want := loadPrefs(path).card(cardContext), (CardPref{cardContext, placeSidebar, cardLarge}); got != want {
			t.Errorf("%+v gave %+v", kept, got)
		}
	}
}

// A card kept at a size its place no longer has is one line there.
func TestAMediumCardOverTheComposerIsOneLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	if err := savePrefs(path, Prefs{Cards: []CardPref{{cardContext, placeComposer, cardMedium}}}); err != nil {
		t.Fatal(err)
	}
	if got, want := loadPrefs(path).card(cardContext), (CardPref{cardContext, placeComposer, cardSmall}); got != want {
		t.Errorf("the card is %+v, want %+v", got, want)
	}
}

// A model whose window is not known has its tokens written alone, a share is
// written of the window it is of, and no request is a dash alone.
func TestContextFigure(t *testing.T) {
	for _, c := range []struct {
		tokens, window int
		want           string
	}{
		{48_000, 400_000, "12% / 400k"},
		{300, 400_000, "<1% / 400k"},
		{0, 1_000_000, notKnown},
		{0, 0, notKnown},
		{48_000, 0, "48k tokens"},
		{300_000, 200_000, "150% / 200k"},
	} {
		figure, of := contextNow{timeline.Context{TotalTokens: c.tokens}, c.window}.figure()
		if got := strings.TrimSpace(figure + " " + of); got != c.want {
			t.Errorf("%d of %d reads %q, want %q", c.tokens, c.window, got, c.want)
		}
	}
}

func TestSnapshotContextCards(t *testing.T) {
	for _, place := range cardPlaces {
		for _, size := range cardSizes[place] {
			a, _ := pricedApp(t)
			a.room.overviewShown.Set(true)
			a.cards.setCard(CardPref{Name: cardContext, Place: place, Size: size})
			snap(t, "card-"+place+"-"+size, snapWidth+overviewWidth, snapHeight, a.View)
			snapEach(t, "card-"+place+"-"+size+"-hover", image.Pt(snapWidth+overviewWidth, snapHeight), a.View, func(tt *ui.Tester) {
				if err := tt.Hover("Context card"); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// A part of the request keeps its tokens beside its name over the composer, as
// wide as the room there is, and does not stand them a card's width apart.
func TestContextPartsStayTogetherOverTheComposer(t *testing.T) {
	r := newCardRig(t)
	for _, place := range cardPlaces {
		r.put(place, cardLarge)
		name, tokens := r.mustFind("Instructions"), r.mustFind("3.4k")
		if gap := tokens.X - (name.X + name.W); gap > partsWidth/2 {
			t.Errorf("%s: %v points between Instructions and its tokens, want under %v", place, gap, float32(partsWidth)/2)
		}
	}
}

// No name of a part is cut, however long the counts are, on the card in the
// sidebar and over the composer.
func TestTheContextCardCutsNoNameOfAPart(t *testing.T) {
	const most = 1_200_000
	parts := []core.ContextPart{
		{Kind: core.ContextPartKindInstruction, Tokens: most}, {Kind: core.ContextPartKindTools, Tokens: most},
		{Kind: core.ContextPartKindSegment, Name: "1", Tokens: most}, {Kind: core.ContextPartKindUser, Tokens: most},
		{Kind: core.ContextPartKindToolResult, Tokens: most}, {Kind: core.ContextPartKindNotice, Tokens: most},
	}
	// Each pair of parts stands beside each other in turn.
	for from := range parts {
		for to := range parts {
			if from == to {
				continue
			}
			held := []core.ContextPart{parts[from], parts[to]}
			r := newCardRig(t)
			state := r.app.convs.current().live.Peek()
			head := core.NewHeader("s1", "", 0)
			head.Number = state.Head() + 1
			state.Apply(core.ContextBuilt{Header: head, Parts: held})
			r.app.convs.current().live.Notify()
			for _, place := range cardPlaces {
				r.put(place, cardLarge)
				for _, part := range heldParts(state.Context()) {
					name := partSigns[part].name
					if box, wide := r.mustFind(name), textWidth(name, sizeCardPart); box.W < wide-1 {
						t.Errorf("%s: %s is %v wide beside %s, want %v", place, name, box.W, thousands(most), wide)
					}
				}
			}
		}
	}
}
