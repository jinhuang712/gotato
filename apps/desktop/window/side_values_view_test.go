package window

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// detailedApp is an App whose one conversation has every detail, in a folder of a
// short name, and what its card says of each. It runs or rests.
func detailedApp(t *testing.T, state cardState) (*App, map[sideDetail]string) {
	t.Helper()
	runs := state == cardRunning
	list := []contract.SessionInfo{{
		ID: "long", Title: "核对项目月度支出和报销记录的完整性", Workspace: "/tmp/daily", Model: "demo/main", Running: runs,
		UpdatedAt: fixedNow.Add(-3 * day), CreatedAt: fixedNow.Add(-390 * day), Last: lastRun("completed", 3*day),
	}}
	a := sideApp(list, Prefs{SideFit: true})
	holds := func(tokens int) {
		a.catalog.hear(contract.Catalog{Models: []contract.ModelInfo{{ID: "demo/main", WindowTokens: tokens}}})
	}
	texts := map[sideDetail]string{showUpdated: "Nov 27, 2026", showCreated: "Nov 5, 2025", showExchanges: "1,234", showContext: "87%"}
	if !runs {
		holds(100000)
		a.side.readings.keep("long", reading{at: list[0].UpdatedAt, exchanges: 1234, tokens: 87000}, list)
		return a, texts
	}
	events := invoiceEvents(t)
	cv := newConversation("long", func() {})
	for _, e := range events[:readingAt(events)] {
		cv.live.Peek().Apply(e)
	}
	cv.stop, cv.feed = func() {}, &feed{}
	a.convs.byID["long"] = cv
	holds(2 * cv.live.Peek().Context().TotalTokens)
	texts[showElapsed], texts[showExchanges], texts[showContext] = "2 min", "1", "50%"
	return a, texts
}

// detailedCard is a card as it is drawn, with what it says of each detail chosen.
type detailedCard struct {
	*drawnSide

	name  string
	title ui.Rect
	texts map[sideDetail]string
	zoom  float32
}

// box is where a text of the card stands, in the points of an unzoomed window.
func (c detailedCard) box(text string) ui.Rect {
	c.t.Helper()
	b := boxOf(c.t, c.Tester, text)
	return ui.Rect{X: b.X / c.zoom, Y: b.Y / c.zoom, W: b.W / c.zoom, H: b.H / c.zoom}
}

// onGuide reports whether two edges stand on one guide.
func onGuide(a, b float32) bool { return a-b <= offGuide && b-a <= offGuide }

// sameRow reports whether two texts of one card stand in one row.
func sameRow(a, b ui.Rect) bool {
	d := a.Center().Y - b.Center().Y
	return d < sideCaptionHeight/2 && d > -sideCaptionHeight/2
}

// starts checks that a detail stands at the start of a row, in line with the
// title, after so many icons.
func (c detailedCard) starts(detail sideDetail, icons int) {
	c.t.Helper()
	want := c.title.X
	if icons > 0 {
		want += float32(icons*(valueIcon+valueGap)) - valueOutdent
	}
	if text, shows := c.texts[detail]; shows && !onGuide(c.box(text).X, want) {
		c.t.Errorf("%s: %s starts at %v, want %v", c.name, detail, c.box(text).X, want)
	}
}

// ends checks that a detail stands at the end of the row of another text.
func (c detailedCard) ends(detail sideDetail, beside string) {
	c.t.Helper()
	text, shows := c.texts[detail]
	if !shows {
		return
	}
	box, other := c.box(text), c.box(beside)
	if !onGuide(box.X+box.W, cardEnd) || !sameRow(box, other) || other.X+other.W > box.X {
		c.t.Errorf("%s: %s stands at %v, want it up to %v beside %q at %v", c.name, detail, box, float32(cardEnd), beside, other)
	}
}

// whole checks that the details show whole under the title, and that only those
// that belong together share a row.
func (c detailedCard) whole() {
	c.t.Helper()
	for detail, text := range c.texts {
		box, whole := c.box(text), c.c.ShapeText(text, figureLook, 0).Width
		if sameRow(box, c.title) || box.X+box.W > cardEnd+offGuide || box.W < whole-offGuide {
			c.t.Errorf("%s: %q is cut or beside the title at %v", c.name, text, box)
		}
		for other, next := range c.texts {
			if other > detail && sameRow(box, c.box(next)) != (detail == showExchanges && other == showContext) {
				c.t.Errorf("%s: %s and %s share a row or are apart", c.name, detail, other)
			}
		}
	}
}

// timed checks that a running time hides the last update, and takes the update
// from the details that show.
func (c detailedCard) timed() {
	c.t.Helper()
	if _, runs := c.texts[showElapsed]; !runs {
		return
	}
	if text, chosen := c.texts[showUpdated]; chosen && c.HasExactText(text) {
		c.t.Errorf("%s: the update shows beside a running time", c.name)
	}
	delete(c.texts, showUpdated)
}

// arranged checks a card of a larger size, whose place is that given or none.
func (c detailedCard) arranged(place string) {
	c.t.Helper()
	c.timed()
	c.whole()
	c.starts(showElapsed, 1)
	c.starts(showCreated, 1)
	c.starts(showExchanges, 1)
	if count, shows := c.texts[showExchanges]; shows {
		c.ends(showContext, count)
	} else {
		c.starts(showContext, 1)
	}
	switch {
	case place != "":
		c.ends(showUpdated, place)
	case c.texts[showCreated] != "":
		c.starts(showUpdated, 1)
	default:
		c.starts(showUpdated, 0)
	}
	if place != "" {
		c.placed(place)
	}
}

// placed checks that the place of a card is right under its title, its icon in
// line with it.
func (c detailedCard) placed(place string) {
	c.t.Helper()
	name, icon := c.box(place), c.box("Folder")
	if row := c.title.Center().Y + titleTall/2 + underGap + sideCaptionHeight/2; !sameRow(name, icon) || !onGuide(name.Center().Y, row) {
		c.t.Errorf("%s: the place stands at %v and %v, not right under the title at %v", c.name, icon, name, c.title)
	}
	if icon.X > c.title.X+offGuide || icon.X < c.title.X-placeOutdent || !onGuide(name.X, icon.X+icon.W+placeApart+float32(iconSize-headIcon)/2) {
		c.t.Errorf("%s: the place starts at %v, %v and not with the title at %v", c.name, icon, name, c.title)
	}
}

// oneLine checks a card of the smallest size: its title and the first detail.
func (c detailedCard) oneLine() {
	c.t.Helper()
	for detail, text := range c.texts {
		first := true
		for other := range c.texts {
			first = first && other >= detail
		}
		text, _, _ = strings.Cut(text, ",")
		if detail == showExchanges {
			text = c.texts[detail]
		}
		if c.HasExactText(text) != first {
			c.t.Errorf("%s: %q shows: %v, want %v, in %q", c.name, text, !first, first, c.Texts())
		} else if first && (!sameRow(c.box(text), c.title) || !onGuide(c.box(text).X+c.box(text).W, cardEnd)) {
			c.t.Errorf("%s: %q stands at %v beside the title at %v", c.name, text, c.box(text), c.title)
		}
	}
	if c.HasExactText("Folder") {
		c.t.Errorf("%s: the card names its place", c.name)
	}
}

// checked draws the card with the details chosen and checks its height, which both
// automatic sizing and the dragging of folders reckon with, and its parts.
func (d *drawnSide) checked(name, place string, texts map[sideDetail]string, zoom float32) {
	d.t.Helper()
	settle(d.Tester)
	_, drawn := d.list()
	h := d.reckoned()
	if diff := h.others[0] - drawn/zoom; diff > fitSlack || diff < -fitSlack {
		d.t.Fatalf("%s: row height off by %v", name, diff)
	}
	p := d.a.prefs.Peek()
	chosen := maps.Clone(texts)
	maps.DeleteFunc(chosen, func(detail sideDetail, _ string) bool { return p.sideDetails()&detail == 0 })
	c := detailedCard{drawnSide: d, name: name, texts: chosen, zoom: zoom}
	c.title = c.box(d.a.convs.sessions.Peek()[0].Title)
	if viewSize.value(p) == sideMinimal {
		c.oneLine()
		return
	}
	c.arranged(place)
}

// Every combination of the details, in every size, with and without the row of a
// place, for a conversation that runs and one that rests, against the same
// long-lived session.
func TestSidebarDetailsFit(t *testing.T) {
	for _, state := range []cardState{cardIdle, cardRunning} {
		runs := state == cardRunning
		a, texts := detailedApp(t, state)
		side := drawSide(t, a, sideSnapHeight)
		for group, place := range map[string]string{groupFolder: "", groupNone: "daily"} {
			for _, size := range sideSizes {
				for choice := sideDetail(0); choice <= allDetails; choice++ {
					a.prefs.change(func(p *Prefs) { p.SideSize, p.SideGroup, p.SideDetails = size.value, group, choice.String() })
					side.checked(fmt.Sprintf("%s by %s, runs %v, %s", size.value, group, runs, choice), place, texts, 1)
				}
			}
		}
	}
}

// A card with every detail, at rest and while it runs.
func TestSnapshotSidebarDetails(t *testing.T) {
	for _, state := range []cardState{cardIdle, cardRunning} {
		runs := state == cardRunning
		a, _ := detailedApp(t, state)
		a.prefs.Set(Prefs{SideSize: sideFull, SideGroup: groupNone, SideDetails: allDetails.String()})
		snapSide(t, fmt.Sprintf("conv-details-running-%v", runs), a, nothing)
	}
}

// The rows are the same at every zoom of the window, with no date cut and none
// moved to another row.
func TestSidebarDetailsFitAtEveryZoom(t *testing.T) {
	for _, state := range []cardState{cardIdle, cardRunning} {
		runs := state == cardRunning
		a, texts := detailedApp(t, state)
		a.prefs.change(func(p *Prefs) { p.SideGroup, p.SideDetails = groupNone, allDetails.String() })
		side := drawSide(t, a, sideSnapHeight)
		for _, zoom := range zooms {
			side.Resize(sideSnapWidth*zoom, sideSnapHeight*zoom)
			side.SetZoom(zoom)
			for _, size := range sideSizes {
				a.prefs.change(func(p *Prefs) { p.SideSize = size.value })
				side.checked(fmt.Sprintf("%s at %v, runs %v", size.value, zoom, runs), "daily", texts, zoom)
			}
		}
	}
}

// The count of the exchanges starts with the titles and the context ends with the
// dates. Crossing ten exchanges or ten percent moves neither, nor the gauges.
func TestSidebarReadingColumns(t *testing.T) {
	list := []contract.SessionInfo{
		{ID: "one", Title: "Release notes", UpdatedAt: fixedNow.Add(-3 * day), Model: "demo/main"},
		{ID: "two", Title: "整理本周的所有报销材料和会议记录", UpdatedAt: fixedNow.Add(-4 * day), Model: "demo/main"},
	}
	a := sideApp(list, Prefs{SideDetails: "updated,exchanges,context"})
	a.catalog.hear(contract.Catalog{Models: []contract.ModelInfo{{ID: "demo/main", WindowTokens: 100000}}})
	a.side.readings.keep("one", reading{at: list[0].UpdatedAt, exchanges: 6, tokens: 7000}, list)
	a.side.readings.keep("two", reading{at: list[1].UpdatedAt, exchanges: 18, tokens: 52000}, list)
	side := drawSide(t, a, sideSnapHeight)
	find := func(text string) ui.Rect { return boxOf(t, side.Tester, text) }
	short, long := find("6"), find("18")
	low, high := find("7%"), find("52%")
	if sameRow(short, find("Nov 27, 2026")) || sameRow(long, find("Nov 26, 2026")) || short.Y != low.Y || long.Y != high.Y {
		t.Error("the figures do not have a row of their own")
	}
	if short.X != long.X || low.X != high.X || low.X+low.W != cardEnd || high.X+high.W != cardEnd {
		t.Errorf("misaligned readings: %v %v, %v %v", short, long, low, high)
	}
	const percentSign = 6
	if !inkedIn(side.Tester, ui.Rect{X: cardEnd - percentSign, Y: low.Y, W: percentSign, H: low.H}) {
		t.Error("a short reading does not reach the end of its row")
	}
}
