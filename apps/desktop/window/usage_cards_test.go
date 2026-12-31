package window

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// usageLabels are the cards of what the conversation cost and used, with the
// label each is found by.
var usageLabels = map[string]string{
	cardCost: "Cost card", cardCache: "Cache card", cardSpeed: "Speed card", cardTokens: "Tokens card", cardFiles: "Files card", cardExtensions: "Extensions card", cardSources: "Sources card",
}

// usageRig is the usage conversation in a window with the sidebar open, its
// preferences kept in a file. The cards stand where they start.
func usageRig(t *testing.T) *cardRig {
	t.Helper()
	a, _ := usageApp(t)
	return rigOf(t, a)
}

// rigOf opens an App in a window with the sidebar open, its preferences kept in
// a file.
func rigOf(t *testing.T, a *App) *cardRig {
	t.Helper()
	a.prefs.path = filepath.Join(t.TempDir(), "window.json")
	a.room.overviewShown.Set(true)
	r := &cardRig{t, a, ui.NewTester(a.View, snapWidth+overviewWidth, snapHeight)}
	settle(r.tt)
	return r
}

// putCard gives a card a place and a size.
func (r *cardRig) putCard(name, place, size string) {
	r.app.cards.setCard(CardPref{Name: name, Place: place, Size: size})
	settle(r.tt)
}

// usageCards are the cards of what the conversation cost and used.
var usageCards = []string{cardCost, cardCache, cardSpeed, cardTokens, cardExtensions, cardSources}

// The cards start small, in the sidebar, two to a row, and are made for the
// conversation only once it has something to say of them.
func TestUsageCardsStartSmall(t *testing.T) {
	r := usageRig(t)
	for _, name := range usageCards {
		want := CardPref{name, placeSidebar, cardSmall}
		if got := r.app.prefs.Peek().card(name); got != want {
			t.Errorf("%s starts as %+v, want %+v", name, got, want)
		}
	}
	cost, cache := r.cardBox("Cost card"), r.cardBox("Cache card")
	if cost.W != cardHalf || cost.H != cardLow || cache.Y != cost.Y || cache.X != cost.X+cost.W+overviewGap {
		t.Errorf("the cards stand at %v and %v", cost, cache)
	}
	for _, name := range []string{cardContext, cardFiles, cardTasks} {
		if got := r.app.prefs.Peek().card(name); got.Size != cardLarge {
			t.Errorf("%s starts as %+v, and the older cards keep their size", name, got)
		}
	}
}

// A layout saved before these cards existed loads, and gets the small usage cards
// and the medium MCP card after the cards it holds.
func TestAnOlderLayoutGetsTheNewCards(t *testing.T) {
	old := []CardPref{{cardContext, placeComposer, cardSmall}, {cardProgress, placeComposer, cardLarge}, {cardFiles, placeSidebar, cardMedium}, {cardTasks, placeSidebar, cardLarge}}
	raw, err := json.Marshal(map[string]any{"cards": old})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := usageApp(t)
	a.prefs.path = filepath.Join(t.TempDir(), "window.json")
	if err := os.WriteFile(a.prefs.path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	a.prefs.Set(loadPrefs(a.prefs.path))
	want := slices.Clone(old)
	for _, name := range usageCards {
		want = append(want, CardPref{name, placeSidebar, cardSmall})
	}
	want = append(want, CardPref{cardMCP, placeSidebar, cardMedium})
	if got := a.prefs.Peek().layout(); !reflect.DeepEqual(got, want) {
		t.Fatalf("the layout is %+v, want %+v", got, want)
	}
	a.room.overviewShown.Set(true)
	r := &cardRig{t, a, ui.NewTester(a.View, snapWidth+overviewWidth, snapHeight)}
	settle(r.tt)
	for _, label := range usageLabels {
		if _, ok := r.tt.Find(label); !ok {
			t.Errorf("the older layout shows no %s: %q", label, r.tt.Texts())
		}
	}
}

// A saved layout that names a card the window does not know loads without it.
func TestALayoutWithAnUnknownCard(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	raw := `{"cards":[{"name":"changed","place":"sidebar","size":"large"},{"name":"files","place":"composer","size":"small"}]}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	a, _ := usageApp(t)
	a.prefs.Set(loadPrefs(path))
	if got, want := a.prefs.Peek().Cards, []CardPref{{cardFiles, placeComposer, cardSmall}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the saved cards are %+v, want %+v", got, want)
	}
	r := rigOf(t, a)
	if card := r.cardBox("Files card"); card.H != controlHeight || r.shows("Changed files card") {
		t.Errorf("the Files card stands at %v: %q", card, r.tt.Texts())
	}
}

// A card shows once the conversation has something to say of it: the cost when
// every model has rates, and the files, the extensions and the sources once there
// is one. The cache and the speed show from the start.
func TestUsageCardsShowWhenTheyHaveSomethingToSay(t *testing.T) {
	r := newCardRig(t)
	for name, want := range map[string]bool{"Cost card": true, "Cache card": true, "Speed card": true, "Tokens card": true, "Files card": true, "Extensions card": false, "Sources card": false} {
		if _, ok := r.tt.Find(name); ok != want {
			t.Errorf("the priced conversation shows %s: %v, want %v", name, ok, want)
		}
	}
	a := sampleApp()
	a.convs.byID["s1"] = newConversation("s1", func() {})
	a.convs.selected.Set("s1")
	bare := rigOf(t, a)
	for name, label := range usageLabels {
		// The cache and the speed always show, with a dash for now.
		reading := name == cardCache || name == cardSpeed
		if _, ok := bare.tt.Find(label); ok != reading {
			t.Errorf("a conversation that used nothing shows %s: %v, want %v", label, ok, reading)
		}
		if reading && !slices.Contains(bare.cardTexts(label), notKnown) {
			t.Errorf("a conversation that used nothing has %s say %q", label, bare.cardTexts(label))
		}
	}
	unpriced := usageRig(t)
	setCatalogModels(unpriced.app, func(models []contract.ModelInfo) []contract.ModelInfo {
		for i := range models {
			models[i].Rates = nil
		}
		return models
	})
	settle(unpriced.tt)
	if _, ok := unpriced.tt.Find("Cost card"); ok {
		t.Error("the cost shows while the model has no rates")
	}
	if _, ok := unpriced.tt.Find("Cache card"); !ok {
		t.Error("the cache does not show while the model has no rates")
	}
	unpriced.putCard(cardCache, placeSidebar, cardLarge)
	if texts := unpriced.cardTexts("Cache card"); !slices.Contains(texts, "Misses") || slices.Contains(texts, "Saved") {
		t.Errorf("the cache of a model with no rates says %q, and what it saved is not known", texts)
	}
}

// says is what a card shows at each size: always, from the medium size on, at
// the medium size alone, and at the large size alone.
type says struct{ always, fromMedium, medium, large []string }

// The cards say more as they grow: one figure small, the kinds from the medium
// size on, and the rest in the large one, in both places.
func TestUsageCardsSizes(t *testing.T) {
	r := usageRig(t)
	total := money(r.app.usage.costFigures.Peek().total)
	rate := r.app.cards.hitRate()
	cases := map[string]says{
		cardCost:       {[]string{"Cost", total}, []string{"Output", "Input", "Cached"}, nil, []string{"Conversation", "Images", "Files", "Web"}},
		cardCache:      {[]string{"Cache", rate, "42m"}, []string{"Cache hit", "Cache write", "Not cached"}, nil, []string{"Misses", "Last miss", "Saved"}},
		cardSpeed:      {[]string{"Speed"}, []string{"Latest", "Average"}, []string{"First token"}, []string{"Peak", "Average first token", "Output"}},
		cardTokens:     {[]string{"Tokens", "126k"}, []string{"Cache hit", "Cache write", "Not cached", "Output"}, nil, []string{"Requests", "Largest request"}},
		cardFiles:      {[]string{"Files"}, []string{"+42", "\u2212118"}, nil, []string{"chat.go", "shot.png", "cards.go", "costs.csv", "~/notes"}},
		cardExtensions: {[]string{"Extensions"}, nil, []string{"Skills"}, []string{"notes", "docs", "invoice-check", "spreadsheet", "Skill"}},
		cardSources:    {[]string{"Sources"}, nil, []string{"Web pages", "Searches"}, []string{"Old files", "help.example.com/faq", "Invoice rules", "tax codes", "Search"}},
	}
	for name, c := range cases {
		for _, place := range cardPlaces {
			for _, size := range cardSizes[place] {
				r.putCard(name, place, size)
				want := map[string]bool{}
				for _, text := range c.always {
					want[text] = true
				}
				for _, text := range c.fromMedium {
					want[text] = size != cardSmall
				}
				for _, text := range c.medium {
					want[text] = size == cardMedium
				}
				for _, text := range c.large {
					want[text] = size == cardLarge
				}
				for text, shown := range want {
					if got := slices.Contains(r.cardTexts(usageLabels[name]), text); got != shown {
						t.Errorf("%s, %s, %s: %q shows: %v, want %v: %q", name, place, size, text, got, shown, r.tt.Texts())
					}
				}
			}
		}
		r.putCard(name, placeSidebar, cardSmall)
	}
}

// A card that is not small is as high as what it shows, whichever its place:
// the last line stands where the height worked out leaves room for it. Under
// its text stand the room of the line, which is the same for every line of a
// table and of a list, and the padding of the card.
func TestUsageCardsAreAsHighAsTheirLines(t *testing.T) {
	r := usageRig(t)
	for _, c := range []struct {
		name, label   string
		medium, large string
		// room is what stands under the text of the last line of a table and
		// of a list, as the card is laid out.
		room, roomList float32
		// open is the last line over the composer where that is another one.
		open string
	}{
		{cardCost, "Cost card", "Cached", "Web", 14, 14.5, ""},
		{cardCache, "Cache card", "Not cached", "Saved", 14, 14.5, ""},
		{cardSpeed, "Speed card", "First token", "Output", 14, 14.5, ""},
		{cardTokens, "Tokens card", "Output", "Largest request", 14, 14.5, "Output"},
		{cardFiles, "Files card", "14", "~/notes", 12, 12, ""},
		{cardExtensions, "Extensions card", "Skills", "spreadsheet", 14, 26, ""},
		{cardSources, "Sources card", "Searches", "vat rates", 14, 26, ""},
	} {
		for _, place := range cardPlaces {
			for _, size := range []string{cardMedium, cardLarge} {
				if !slices.Contains(cardSizes[place], size) {
					continue
				}
				r.putCard(c.name, place, size)
				last, want := c.medium, c.room
				if size == cardLarge {
					last, want = c.large, c.roomList
				}
				if size == cardLarge && place == placeComposer {
					last = cmp.Or(c.open, last)
				}
				card, text := r.cardBox(c.label), r.mustFind(last)
				if spare := card.Y + card.H - (text.Y + text.H); spare < want-1 || spare > want+1 {
					t.Errorf("%s, %s, %s: %q ends %v over the card's foot, want %v", c.name, place, size, last, spare, want)
				}
			}
		}
		r.putCard(c.name, placeSidebar, cardSmall)
	}
}

// cardLabels are the labels of every card.
var cardLabels = []string{"Context card", "Progress card", "Background card", "Cost card", "Cache card", "Speed card", "Tokens card", "Files card", "Extensions card", "Sources card"}

// cardTexts are the texts a card shows, which stand in the tree between its
// label and the label of the card after it.
func (r *cardRig) cardTexts(label string) []string {
	all := r.tt.Texts()
	from := slices.Index(all, label)
	if from < 0 {
		return nil
	}
	to := len(all)
	for i := from + 1; i < len(all); i++ {
		if slices.Contains(cardLabels, all[i]) {
			to = i
			break
		}
	}
	return all[from+1 : to]
}

// mustFind is where a text shows.
func (r *cardRig) mustFind(text string) ui.Rect {
	r.t.Helper()
	box, ok := r.tt.Find(text)
	if !ok {
		r.t.Fatalf("%q does not show: %q", text, r.tt.Texts())
	}
	return box
}

// lineSlack is how much wider a line of figures is than what it says, in points:
// each figure is measured to the next whole point.
const lineSlack = 6

// The small card over the composer is as wide as what it says, and one line
// high.
func TestUsageCardsLine(t *testing.T) {
	r := usageRig(t)
	for name, last := range map[string]func() string{
		cardCost:   func() string { return money(r.app.usage.costFigures.Peek().total) },
		cardCache:  func() string { return r.app.usage.ends.Peek().words() },
		cardSpeed:  func() string { return latency(r.app.usage.speedNow.Peek().firstToken) },
		cardTokens: func() string { return "126k" },
		// The last kinds of what the conversation used have counts of their own.
		cardFiles:      func() string { return "14" },
		cardExtensions: func() string { return "4" },
		cardSources:    func() string { return "5" },
	} {
		r.putCard(name, placeComposer, cardSmall)
		card, end := r.cardBox(usageLabels[name]), r.mustFind(last())
		if spare := card.X + card.W - end.X - end.W; card.H != controlHeight || spare < smallPad || spare > smallPad+lineSlack {
			t.Errorf("%s: the card %v has %v after its last figure %v, want about %v", name, card, spare, end, smallPad)
		}
	}
}

// The menu of a card is the one every card has, at its sizes and its places.
func TestUsageCardsHaveTheCardMenu(t *testing.T) {
	r := usageRig(t)
	r.putCard(cardFiles, placeSidebar, cardSmall)
	for name, label := range usageLabels {
		if err := r.tt.RightClick(label); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		r.tt.Frame()
		if !r.shows("Small") || !r.shows("Medium") || !r.shows("Large") || !r.shows("Show as composer tag") {
			t.Errorf("the menu of %s offers %q", name, r.tt.Texts())
		}
		r.tt.Key(0, ui.KeyEscape)
		settle(r.tt)
	}
}

// The six small cards stand two to a row after the others.
func TestDefaultOverviewCardRows(t *testing.T) {
	r := usageRig(t)
	var boxes []ui.Rect
	for _, label := range []string{"Context card", "Files card", "Background card", "Cost card", "Cache card", "Speed card", "Tokens card", "Extensions card", "Sources card"} {
		boxes = append(boxes, r.cardBox(label))
	}
	for i, box := range boxes[3:] {
		wantX := float32(overviewPad)
		if i%2 == 1 {
			wantX += cardHalf + overviewGap
		}
		if box.W != cardHalf || box.H != cardLow || box.X-boxes[0].X != wantX-overviewPad {
			t.Errorf("small card %d stands at %v", i, box)
		}
		if wantY := boxes[3].Y + float32(i/2)*(cardLow+overviewGap); box.Y != wantY {
			t.Errorf("small card %d stands at %v vertically, want %v", i, box.Y, wantY)
		}
	}
	if boxes[3].Y <= boxes[2].Y+boxes[2].H {
		t.Errorf("the small cards stand at %v over the tasks at %v", boxes[3], boxes[2])
	}
	if got := len(r.app.prefs.Peek().layout()); got != len(deckNames()) {
		t.Errorf("the layout holds %d cards, want %d", got, len(deckNames()))
	}
}

func TestSnapshotUsageCards(t *testing.T) {
	for name, label := range usageLabels {
		for _, place := range cardPlaces {
			for _, size := range cardSizes[place] {
				r := usageRig(t)
				// The files give way, so that the last card is in view.
				r.putCard(cardFiles, placeSidebar, cardSmall)
				r.putCard(name, place, size)
				id := fmt.Sprintf("%s-%s-%s", name, place, size)
				snapCard(t, r.app, id, label)
			}
		}
	}
	r := usageRig(t)
	snap(t, "usage-defaults", snapWidth+overviewWidth, snapHeight, r.app.View)
}

// The figures of the small cards stand the same way under their titles, so
// that a card with a line under its figure and one with none put them at one
// height in a row.
func TestSmallCardFiguresStandUnderTheirTitles(t *testing.T) {
	r := usageRig(t)
	r.putCard(cardFiles, placeSidebar, cardSmall)
	figures := map[string]string{"Cost": money(r.app.usage.costFigures.Peek().total), "Cache": r.app.cards.hitRate(), "Files": "15", "Sources": "8"}
	var under float32 = -1
	for title, figure := range figures {
		head, ok := r.tt.Find(title)
		if !ok {
			t.Fatalf("no %s: %q", title, r.tt.Texts())
		}
		big, ok := r.tt.Find(figure)
		if !ok {
			t.Fatalf("no figure %s: %q", figure, r.tt.Texts())
		}
		if got := big.Y - head.Y; under < 0 {
			under = got
		} else if got != under {
			t.Errorf("the figure of %s stands %v under its title, the others %v", title, got, under)
		}
	}
}
