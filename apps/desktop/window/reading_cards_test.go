package window

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// readingCard lists what a card shows at each size before its first reading.
type readingCard struct {
	name, label string
	blank       map[string][]string
}

var readingCards = []readingCard{
	{cardContext, "Context card", map[string][]string{
		cardSmall: {"Context", "—"}, cardMedium: {"Context", "—"}, cardLarge: {"Context", "—"},
	}},
	{cardCache, "Cache card", map[string][]string{
		cardSmall:  {"Cache", "—"},
		cardMedium: {"Cache", "—", "Cache hit", "—", "Cache write", "—", "Not cached", "—"},
		cardLarge:  {"Cache", "—", "Cache curves", "Cache hit", "—", "Cache write", "—", "Not cached", "—", "Misses", "—"},
	}},
	{cardSpeed, "Speed card", map[string][]string{
		cardSmall:  {"Speed", "—"},
		cardMedium: {"Speed", "—", "Speed curve", "Latest", "—", "Average", "—", "First token", "—"},
		cardLarge:  {"Speed", "—", "Speed curve", "Latest", "—", "Average", "—", "Peak", "—", "Average first token", "—", "Output", "—"},
	}},
}

// says checks all that a card says, which ends where the composer starts for the
// last card over it.
func (r *cardRig) says(when, label string, want ...string) {
	r.t.Helper()
	got := r.cardTexts(label)
	if end := slices.Index(got, "Expand composer"); end >= 0 {
		got = got[:end]
	}
	if !slices.Equal(got, want) {
		r.t.Errorf("%s: %s says %q, want %q", when, label, got, want)
	}
}

// showsReadings checks that the three cards show, each once, with the others named
// and no more.
func (r *cardRig) showsReadings(when string, others ...string) {
	r.t.Helper()
	for _, kind := range cardDeck() {
		want := 0
		if slices.ContainsFunc(readingCards, func(c readingCard) bool { return c.name == kind.name }) || slices.Contains(others, kind.name) {
			want = 1
		}
		if n := r.count(kind.title + " card"); n != want {
			r.t.Errorf("%s: %d of the %s card, want %d", when, n, kind.title, want)
		}
	}
}

// saysNothingMeasured checks that the three cards show as they stand with
// nothing measured, and no other card.
func (r *cardRig) saysNothingMeasured(when string) {
	r.t.Helper()
	r.showsReadings(when)
	for _, c := range readingCards {
		r.says(when, c.label, c.blank[r.app.prefs.Peek().card(c.name).Size]...)
	}
}

// chatTurn is one reply of a plain conversation, which ends two seconds after its
// request, with its first piece after half a second.
func chatTurn(cv *conversation, number int, usage models.Usage) []core.Event {
	at, last := speedStart.Add(time.Duration(number)*time.Minute), cv.state().Head()
	head := func(after time.Duration) core.Header {
		last++
		return core.Header{SessionID: "s1", RunID: "run-1", Turn: models.TurnNumber(number), Number: last, Time: at.Add(after)}
	}
	message := models.AssistantMessage("Hello! How can I help?")
	message.ID, message.Usage = models.MessageID(fmt.Sprint("reply-", number)), usage
	return []core.Event{
		core.ContextBuilt{Header: head(0), Parts: []core.ContextPart{{Kind: core.ContextPartKindUser, Tokens: 1000}}},
		core.TurnStarted{Header: head(0)}, core.ReplyStarted{Header: head(0), MessageID: message.ID},
		core.TextDelta{Header: head(500 * time.Millisecond), MessageID: message.ID, Text: "Hello!"},
		core.ReplyEnded{Header: head(2 * time.Second), Model: "unpriced", Message: message},
		core.TurnEnded{Header: head(2 * time.Second), Usage: usage},
	}
}

// hears folds a reply with the given usage into the open conversation.
func (r *cardRig) hears(number int, usage models.Usage) {
	cv := r.app.convs.current()
	for _, e := range chatTurn(cv, number, usage) {
		cv.state().Apply(e)
	}
	cv.live.Notify()
	settle(r.tt)
}

// greeting is what a provider with no prompt cache reports of a greeting, which
// is 40 tokens a second.
var greeting = models.Usage{InputTokens: 1000, OutputTokens: 60}

// blankRig is an open conversation with no Event yet.
func blankRig(t *testing.T) *cardRig {
	t.Helper()
	a := sampleApp()
	a.convs.byID["s1"] = newConversation("s1", func() {})
	a.convs.selected.Set("s1")
	return rigOf(t, a)
}

// A greeting shows the three readings in the default layout, the cache and the
// speed side by side, and the tokens it took. The provider said nothing of a cache,
// which is a dash with no curve under it.
func TestAGreetingShowsTheThreeReadings(t *testing.T) {
	r := blankRig(t)
	r.hears(1, greeting)
	r.showsReadings("after a greeting", cardTokens)
	r.says("after a greeting", "Context card", "Context", "50% / 2k", "Conversation", "1k")
	r.says("after a greeting", "Cache card", "Cache", "—")
	r.says("after a greeting", "Speed card", "Speed", "0.5s", "40", "tok/s", "Speed curve")
	context, cache, speed := r.cardBox("Context card"), r.cardBox("Cache card"), r.cardBox("Speed card")
	want := ui.Rect{X: context.X, Y: context.Y + context.H + overviewGap, W: cardHalf, H: cardLow}
	if cache != want {
		t.Errorf("the cache stands at %v, want %v", cache, want)
	}
	if want.X += cardHalf + overviewGap; speed != want {
		t.Errorf("the speed stands at %v, want %v", speed, want)
	}
}

// With nothing measured the three cards say a dash at every size in both places,
// as wide as with readings, and open their details.
func TestReadingCardsSayADashWithNothingMeasured(t *testing.T) {
	full := usageRig(t)
	for _, c := range readingCards {
		for _, place := range cardPlaces {
			for _, size := range cardSizes[place] {
				when := c.name + ", " + place + ", " + size
				r := blankRig(t)
				r.putCard(c.name, place, size)
				r.saysNothingMeasured(when)
				full.putCard(c.name, place, size)
				// A Composer tag is as wide as what it says.
				tag := place == placeComposer && size == cardSmall
				if box, whole := r.cardBox(c.label), full.cardBox(c.label); !tag && box.W != whole.W {
					t.Errorf("%s: the card is %v wide, and with readings %v", when, box.W, whole.W)
				}
				r.click(c.label)
				if r.app.panes.now.Peek().target.card != c.name {
					t.Errorf("%s: a click opened %+v", when, r.app.panes.now.Peek())
				}
				r.tt.Key(0, ui.KeyEscape)
				settle(r.tt)
				if got := r.app.prefs.Peek().card(c.name); got != (CardPref{c.name, place, size}) || !r.shows(c.label) {
					t.Errorf("%s: back from its details the card is %+v", when, got)
				}
			}
		}
	}
}

// The details of a conversation with nothing in it say so, and not a measure of
// nothing or how to widen a range. Those of the speed show its charts as the
// first reply ends.
func TestDetailsWithNothingMeasured(t *testing.T) {
	for _, c := range []struct{ name, says string }{{cardContext, notKnown}, {cardCache, "No cache use yet"}, {cardSpeed, "No replies yet"}} {
		r := blankRig(t)
		r.app.panes.showInspection(inspectionTarget{card: c.name})
		settle(r.tt)
		if !r.shows(c.says) || r.shows("0%") || r.shows("Show all replies") {
			t.Errorf("the details of %s show %q, want %q", c.name, r.tt.Texts(), c.says)
		}
		r.hears(1, greeting)
		if c.name == cardSpeed && (!r.shows("Output speed 40.0") || r.shows(c.says)) {
			t.Errorf("the speed after a reply shows %q", r.tt.Texts())
		}
	}
}

// A reply whose output the provider did not count has no speed, and keeps the
// time to its first token at every size and in the details.
func TestAFirstTokenWithNoSpeed(t *testing.T) {
	a, _ := usageAppWith(t, speedEvents([]speedReply{{0, 2_000_000, 500_000, 0, false}}))
	r := rigOf(t, a)
	says := map[string][]string{
		cardSmall:  {"Speed", "—", "500 ms"},
		cardMedium: {"Speed", "500 ms", "—", "Speed curve", "Latest", "—", "Average", "—", "First token", "500 ms"},
		cardLarge:  {"Speed", "500 ms", "—", "Speed curve", "Latest", "—", "Average", "—", "Peak", "—", "Average first token", "500 ms", "Output", "—"},
	}
	for _, place := range cardPlaces {
		for _, size := range cardSizes[place] {
			r.putCard(cardSpeed, place, size)
			want := says[size]
			if size == cardSmall && place == placeSidebar {
				want = []string{"Speed", "0.5s", "—"}
			}
			r.says(place+", "+size, "Speed card", want...)
		}
	}
	r.putCard(cardSpeed, placeComposer, cardSmall)
	if card, end := r.cardBox("Speed card"), r.mustFind("500 ms"); end.X+end.W > card.X+card.W-smallPad {
		t.Errorf("the tag %v cuts its first token at %v", card, end)
	}
	r.click("Speed card")
	at := slices.Index(r.tt.Texts(), "Total output")
	if at < 0 || r.tt.Texts()[at+1] != notKnown || !r.shows("Output speed —") || !r.shows("First token 0.50") {
		t.Errorf("the details show %q", r.tt.Texts())
	}
}

// A speed and the time to a first token that stand together are of one reply: a
// reply with no speed does not lend its time to the speed of another, and one
// that streams shows its own.
func TestASpeedKeepsItsOwnFirstToken(t *testing.T) {
	counted, bare := speedReply{0, 2_000_000, 500_000, 60, false}, speedReply{0, 2_000_000, 800_000, 0, false}
	later := func(r speedReply) speedReply {
		r.at = 10_000_000
		return r
	}
	for _, c := range []struct {
		name    string
		replies []speedReply
		want    speedReading
	}{
		{"a speed, then none", []speedReply{counted, later(bare)}, speedReading{rate: 40, firstToken: 500 * time.Millisecond}},
		{"none, then a speed", []speedReply{bare, later(counted)}, speedReading{rate: 40, firstToken: 500 * time.Millisecond}},
		{"none twice", []speedReply{{0, 2_000_000, 500_000, 0, false}, later(bare)}, speedReading{firstToken: 800 * time.Millisecond}},
	} {
		a, cv := usageAppWith(t, speedEvents(c.replies))
		r := rigOf(t, a)
		if got := a.usage.speedNow.Peek(); got != c.want {
			t.Errorf("%s: the reading is %+v, want %+v", c.name, got, c.want)
		}
		head := func(after time.Duration) core.Header {
			return core.Header{SessionID: "s1", RunID: "run-2", Turn: 3, Number: cv.state().Head() + 1, Time: speedStart.Add(time.Minute + after)}
		}
		cv.state().Apply(core.TurnStarted{Header: head(0)})
		cv.state().Apply(core.ReplyStarted{Header: head(0), MessageID: "live"})
		for _, after := range []time.Duration{time.Second, 1200 * time.Millisecond} {
			cv.state().Apply(core.TextDelta{Header: head(after), MessageID: "live", Text: "Hello there, how are you? Hello!"})
		}
		cv.live.Notify()
		settle(r.tt)
		if got, want := a.usage.speedNow.Peek(), (speedReading{80, time.Second, true}); got != want {
			t.Errorf("%s: the reading of the next reply is %+v, want %+v", c.name, got, want)
		}
	}
}

// The cache goes from a dash to the readings of the first request that used it:
// one that only wrote to it read a true nothing, and the next one a share.
func TestTheCacheFollowsItsFirstUse(t *testing.T) {
	r := blankRig(t)
	r.putCard(cardCache, placeSidebar, cardLarge)
	r.hears(1, greeting)
	r.says("with no cache", "Cache card", readingCards[1].blank[cardLarge]...)
	if n := len(r.app.usage.curve.Peek()); n != 0 {
		t.Errorf("the curves have %d points with no cache", n)
	}
	r.hears(2, models.Usage{InputTokens: 1000, CacheWriteTokens: 1000, OutputTokens: 60})
	r.says("written alone", "Cache card", "Cache", "0%", "Cache curves", "Cache hit", "0%", "0", "Cache write", "50%", "1k", "Not cached", "50%", "1k", "Misses", "0")
	r.hears(3, models.Usage{InputTokens: 2000, CacheReadTokens: 1000, OutputTokens: 60})
	r.says("read", "Cache card", "Cache", "25%", "Cache curves", "Cache hit", "25%", "1k", "Cache write", "25%", "1k", "Not cached", "50%", "2k", "Misses", "0")
}

// The cards say what is known of the open conversation: a dash while its history
// is on its way, whatever the one before it said, and then its own readings.
func TestReadingsFollowTheConversation(t *testing.T) {
	r := usageRig(t)
	before := r.cardTexts("Speed card")
	late := newConversation("s2", func() {})
	late.read.Set(false)
	r.app.convs.byID["s2"] = late
	r.app.convs.selected.Set("s2")
	settle(r.tt)
	r.saysNothingMeasured("while the history is read")
	late.read.Set(true)
	r.hears(1, greeting)
	r.says("once it is read", "Speed card", "Speed", "0.5s", "40", "tok/s", "Speed curve")
	r.app.convs.selected.Set("s1")
	settle(r.tt)
	r.says("back in the first one", "Speed card", before...)
}

// A card with nothing measured is sized, moved to the other place and dragged as
// any other is.
func TestAReadingCardMovesWithNothingMeasured(t *testing.T) {
	r := blankRig(t)
	is := func(place, size string) {
		t.Helper()
		if got, want := r.app.prefs.Peek().card(cardCache), (CardPref{cardCache, place, size}); got != want {
			t.Errorf("the card is %+v, want %+v", got, want)
		}
	}
	byLetter(t, r.tt, "Cache card", sizeKeys[cardMedium])
	is(placeSidebar, cardMedium)
	byLetter(t, r.tt, "Cache card", ui.KeyV)
	is(placeComposer, cardSmall)
	byLetter(t, r.tt, "Cache card", ui.KeyV)
	is(placeSidebar, cardSmall)
	r.drop("Cache card", overTalk)
	is(placeComposer, cardSmall)
}

// Panel cards and full-width Composer cards show before the first message.
// They have no actions until a Session opens.
func TestReadingCardsOfANewConversation(t *testing.T) {
	for _, cards := range [][]CardPref{nil, {{cardContext, placeComposer, cardLarge}, {cardCache, placeSidebar, cardLarge}, {cardSpeed, placeSidebar, cardSmall}}} {
		w := newRig(t)
		w.tt.Resize(snapWidth+overviewWidth, snapHeight)
		w.app.prefs.change(func(p *Prefs) { p.Cards = slices.Clone(cards) })
		w.app.ToggleOverview()
		r := &cardRig{t, w.app, w.tt}
		settle(r.tt)
		r.saysNothingMeasured("before the first message")
		for _, c := range readingCards {
			if as, ok := r.tt.AccessNamed(c.label); !ok || as.Role == ui.RoleButton || as.Focusable {
				t.Errorf("%s reads as %+v", c.label, as)
			}
			if box, panel := r.cardBox(c.label), w.app.prefs.Peek().card(c.name).Place == placeSidebar; (box.X > snapWidth) != panel {
				t.Errorf("%s stands at %v, in the panel: %v", c.label, box, panel)
			}
			r.hold(c.label, overTalk)
			if w.app.lift.name.Peek() != "" {
				t.Errorf("%s was picked up", c.label)
			}
			r.tt.Release(overTalk)
			r.tt.ClickAt(r.at(c.label, cardPadY))
			_ = r.tt.RightClick(c.label)
			settle(r.tt)
			if w.app.panes.shown() != paneBody || menuOpen(r.tt) {
				t.Errorf("%s opened something: %q", c.label, r.tt.Texts())
			}
		}
		if n := w.daemon.count(func() int { return len(w.daemon.created) }); n != 0 || len(w.app.convs.byID) != 0 {
			t.Errorf("the cards made %d Sessions and %d conversations", n, len(w.app.convs.byID))
		}
		if got := w.app.prefs.Peek().Cards; !slices.Equal(got, cards) {
			t.Errorf("the layout is %+v, want %+v", got, cards)
		}

		w.running()
		r.showsReadings("in a conversation")
		r.click("Speed card")
		if w.app.panes.shown() != paneInspection {
			t.Error("the card of the conversation does not open")
		}
		w.app.NewConversation()
		settle(r.tt)
		r.saysNothingMeasured("in the next new conversation")
	}
}

// The tag row waits for a Session, even when a short window turns a card into a tag.
func TestComposerTagsWaitForASession(t *testing.T) {
	w := newRig(t)
	r := &cardRig{t, w.app, w.tt}
	cards := []CardPref{{cardSpeed, placeComposer, cardSmall}, {cardCache, placeComposer, cardSmall}}
	w.app.prefs.change(func(p *Prefs) { p.Cards = slices.Clone(cards) })
	noTags := func(when string) {
		t.Helper()
		settle(w.tt)
		if h := w.app.cards.composerHeight.Peek(); h != 0 {
			t.Errorf("%s: tag row takes %v points", when, h)
		}
		for _, c := range cards {
			if _, ok := w.tt.AccessNamed(cardOf(c.Name).title + " card"); ok {
				t.Errorf("%s: %s tag is accessible", when, c.Name)
			}
		}
	}
	noTags("new conversation")
	w.tt.Type("a draft")
	noTags("before sending")
	w.running()
	r.says("in a conversation", "Speed card", "Speed", "—")
	r.says("in a conversation", "Cache card", "Cache", "—")
	w.app.NewConversation()
	noTags("another new conversation")
	if got := w.app.prefs.Peek().Cards; !slices.Equal(got, cards) {
		t.Errorf("the layout is %+v, want %+v", got, cards)
	}
	w.tt.Resize(snapWidth, roomLow-1)
	w.app.prefs.change(func(p *Prefs) { putCard(p, CardPref{cardSpeed, placeComposer, cardLarge}) })
	noTags("short window")
}

// Dashes cost nothing at rest: no timer waits for the end of a cache that was
// not used, and no frame is drawn.
func TestReadingCardsDrawNoFramesAtRest(t *testing.T) {
	r := blankRig(t)
	setCatalogModels(r.app, func(models []contract.ModelInfo) []contract.ModelInfo {
		for i := range models {
			models[i].CacheMinutes = 60
		}
		return models
	})
	r.hears(1, greeting)
	c := quietOf(t, r.app, time.Minute)
	c.putCard(cardCache, placeSidebar, cardLarge)
	if n := c.tt.Timers(); n != 0 {
		t.Errorf("the idle window has %d timers, want zero", n)
	}
	if n := c.frames(3 * time.Hour); n != 0 {
		t.Errorf("the idle window drew %d frames, want zero", n)
	}
}

func TestSnapshotReadingCards(t *testing.T) {
	for _, place := range cardPlaces {
		for _, size := range cardSizes[place] {
			r := blankRig(t)
			for _, c := range readingCards {
				r.putCard(c.name, place, size)
			}
			snap(t, "readings-"+place+"-"+size, snapWidth+overviewWidth, snapHeight, r.app.View)
		}
	}
	snap(t, "readings-new", snapWidth+overviewWidth, snapHeight, rigOf(t, sampleApp()).app.View)
}
