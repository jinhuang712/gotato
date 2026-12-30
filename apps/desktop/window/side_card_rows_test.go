package window

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// planAs writes the rows of a card in one line: a comma between the parts of a
// row, and a bar between two rows. A value with no icon is bare.
func planAs(r sideRows) string {
	var out []string
	for _, row := range r.rows[:r.n] {
		var parts []string
		if row.place.svg != nil {
			parts = append(parts, "place")
		}
		for _, part := range []sidePart{row.left, row.right} {
			said := strings.ReplaceAll(part.kind.String(), ",", "+")
			switch part.icons {
			case part.kind:
			case 0:
				said = "bare " + said
			default:
				said += " with the icons of " + part.icons.String()
			}
			if part.kind != 0 {
				parts = append(parts, said)
			}
		}
		out = append(out, strings.Join(parts, ", "))
	}
	return strings.Join(out, " | ")
}

// The place has the first row and the last update its end, while both fit whole.
// A running time has a row of its own and hides the update, the created date stands
// alone unless it reads as an update that shows, and the figures share the last row.
// What does not fit beside the other goes under it.
func TestCardRows(t *testing.T) {
	const long = "a-folder-with-a-long-name"
	started := liveFacts{since: fixedNow.Add(-2 * time.Minute)}
	old := contract.SessionInfo{UpdatedAt: fixedNow.Add(-3 * day), CreatedAt: fixedNow.Add(-9 * day)}
	sameDay := contract.SessionInfo{UpdatedAt: fixedNow.Add(-3 * day), CreatedAt: fixedNow.Add(-3*day - time.Hour)}
	paused, pausedDay := old, sameDay
	paused.Pause, pausedDay.Pause = contract.PausePaused, contract.PausePaused
	card := func(s contract.SessionInfo, state cardState, place string, details sideDetail) cardSource {
		return cardSource{session: s, state: state, live: started, place: place, placeIcon: mono(iconFolder), now: fixedNow, details: details, known: true, exchanges: 18, share: 0.5}
	}
	huge := card(old, cardIdle, "", showExchanges|showContext)
	huge.exchanges, huge.share = 1e15, 1e6
	unknown := card(old, cardRunning, "my-site", showElapsed|showUpdated)
	unknown.live = liveFacts{}
	side := drawSide(t, sideApp(nil, Prefs{}), sideSnapHeight)
	for name, c := range map[string]struct {
		card cardSource
		want string
	}{
		"the update beside the place":       {card(old, cardIdle, "my-site", showUpdated), "place, bare updated"},
		"the update under a long place":     {card(old, cardIdle, long, showUpdated), "place | bare updated"},
		"a place alone":                     {card(old, cardIdle, "my-site", showStatus), "place"},
		"the update alone":                  {card(old, cardDone, "", showUpdated), "bare updated"},
		"a Run hides its update":            {card(old, cardRunning, "", showElapsed|showUpdated), "running"},
		"a Run under its place":             {card(old, cardRunning, "my-site", showElapsed|showUpdated), "place | running"},
		"a Run with no update":              {card(old, cardRunning, "my-site", showElapsed), "place | running"},
		"a Run whose time is not shown":     {card(old, cardRunning, "my-site", showUpdated), "place, bare updated"},
		"a Run that is paused":              {card(paused, cardRunning, "my-site", showElapsed|showUpdated), "place, bare updated"},
		"a Run that is over":                {card(old, cardDone, "my-site", showElapsed|showUpdated), "place, bare updated"},
		"a Run whose start is not known":    {unknown, "place, bare updated"},
		"the created date apart":            {card(old, cardIdle, "my-site", showUpdated|showCreated), "place, updated | created"},
		"the created date with no update":   {card(old, cardIdle, "my-site", showCreated), "place | created"},
		"both dates as one":                 {card(sameDay, cardIdle, "x", showUpdated|showCreated), "place, updated+created"},
		"both dates as one under the place": {card(sameDay, cardIdle, "my-site-and-more", showUpdated|showCreated), "place | updated+created"},
		"a shared date during a Run":        {card(sameDay, cardRunning, "x", showElapsed|showUpdated|showCreated), "place | running | created"},
		"both dates as one while paused":    {card(pausedDay, cardRunning, "x", showElapsed|showUpdated|showCreated), "place, updated+created"},
		"the figures":                       {card(old, cardIdle, "my-site", showUpdated|showExchanges|showContext), "place, bare updated | exchanges, context"},
		"the exchanges alone":               {card(old, cardIdle, "my-site", showUpdated|showExchanges), "place, bare updated | exchanges"},
		"the context alone":                 {card(old, cardIdle, "", showUpdated|showContext), "bare updated | context"},
		"figures too wide for one row":      {huge, "exchanges | context"},
		"everything":                        {card(old, cardRunning, long, allDetails), "place | running | created | exchanges, context"},
	} {
		for _, size := range []string{sideFull, sideCompact} {
			if got := planAs(c.card.facts(size).rows(side.c)); got != c.want {
				t.Errorf("%s, %s: the rows are %q, want %q", name, size, got, c.want)
			}
		}
		if got := planAs(c.card.facts(sideMinimal).rows(side.c)); got != "" {
			t.Errorf("%s, minimal: the rows are %q", name, got)
		}
	}
}

// Under every heading but its own a card names its place: a Workspace, a folder
// or Conversations, its icon in line with the title and its update at the end of
// the row. Nothing stands in the column of the mark.
func TestCardPlaceStandsUnderItsTitle(t *testing.T) {
	list := []contract.SessionInfo{at("named", taxesDir, day, time.Hour), at("plain", "/Users/sam/notes", day, 2*time.Hour), at("free", "", day, 3*time.Hour)}
	marks := map[string]struct{ icon, name, updated string }{
		"named": {"Workspace", "Taxes", "09:00"}, "plain": {"Folder", "notes", "08:00"}, "free": {noFolder, conversationsGroup, "07:00"},
	}
	pins := map[string]time.Time{"named": fixedNow, "plain": fixedNow, "free": fixedNow}
	for name, p := range map[string]Prefs{"no groups": {SideGroup: groupNone}, "by date": {SideGroup: groupDate}, "pinned": {Pinned: pins}} {
		for _, size := range []string{sideFull, sideCompact} {
			for id, want := range marks {
				a := spaceSnapApp(p)
				a.prefs.change(func(p *Prefs) { p.SideSize = size })
				a.convs.sessions.hear(list)
				tt := ui.NewTester(a.View, sideSnapWidth, sideSnapHeight)
				settle(tt)
				// A card is the first to name its place: the header of it, if any, is under the pins.
				title, icon, place, updated := boxOf(t, tt, id), boxOf(t, tt, want.icon), boxOf(t, tt, want.name), boxOf(t, tt, want.updated)
				if icon.W != headIcon || icon.X > title.X || icon.X < title.X-placeOutdent || !onGuide(place.X, icon.X+icon.W+placeApart+float32(iconSize-headIcon)/2) {
					t.Errorf("%s, %s: the icon of %s stands at %v and its name at %v, the title at %v", name, size, id, icon, place, title)
				}
				if !sameRow(icon, place) || !sameRow(place, updated) || updated.X+updated.W != cardEnd {
					t.Errorf("%s, %s: %s has its place at %v and its update at %v", name, size, id, place, updated)
				}
				gutter := ui.Rect{X: title.X - rowIndent, Y: icon.Y, W: rowIndent - placeOutdent, H: icon.H}
				if inkedIn(tt, gutter) || !inkedIn(tt, ui.Rect{X: title.X - placeOutdent, Y: icon.Y, W: headIcon, H: icon.H}) {
					t.Errorf("%s, %s: the icon of %s is not drawn under the title", name, size, id)
				}
			}
		}
	}
}

// A last update has no icon where it is the only time that shows, in every size. A
// date that is both keeps both icons.
func TestOnlyALoneUpdateHasNoIcon(t *testing.T) {
	list := []contract.SessionInfo{{ID: "one", Title: "One", UpdatedAt: fixedNow.Add(-3 * day), CreatedAt: fixedNow.Add(-3*day - time.Hour)}}
	a := sideApp(list, Prefs{})
	tt := ui.NewTester(a.View, sideSnapWidth, sideSnapHeight)
	for _, size := range sideSizes {
		text := "Nov 27, 2026"
		if size.value == sideMinimal {
			text = "Nov 27"
		}
		for details, icons := range map[sideDetail]int{showUpdated: 0, showCreated: 1, showUpdated | showCreated: 2} {
			if size.value == sideMinimal && icons > 1 {
				// The smallest card has room for the update alone.
				icons = 0
			}
			a.prefs.change(func(p *Prefs) { p.SideSize, p.SideDetails = size.value, details.String() })
			settle(tt)
			box := boxOf(t, tt, text)
			for i := range 2 {
				slot := ui.Rect{X: box.X - float32((i+1)*(valueIcon+valueGap)), Y: box.Y, W: valueIcon, H: box.H}
				if got := inkedIn(tt, slot); got != (i < icons) {
					t.Errorf("%s, %s: icon %d from the date shows: %v", size.value, details, i+1, got)
				}
			}
			card, _ := tt.AccessByRole(ui.RoleButton, "One "+text)
			if said := "Last updated Fri, Nov 27, 2026, 10:00"; details&showUpdated != 0 && !strings.Contains(card.Description, said) {
				t.Errorf("%s, %s: the card is described as %q", size.value, details, card.Description)
			}
		}
	}
}

// The last update has its icon while a created date of its own shows too, and loses
// it as that goes. A running time hides the update, which is back as the person
// turns the time off or the Run is paused. The figures of the conversation are no
// times, and the smallest card shows no second value.
func TestUpdateKeepsItsIconBesideAnotherTime(t *testing.T) {
	for _, state := range []cardState{cardIdle, cardRunning} {
		runs := state == cardRunning
		a, _ := detailedApp(t, state)
		tt := ui.NewTester(a.View, sideSnapWidth, sideSnapHeight)
		marked := func(name, text string, want bool) {
			t.Helper()
			settle(tt)
			box := boxOf(t, tt, text)
			slot := ui.Rect{X: box.X - valueIcon - valueGap, Y: box.Y, W: valueIcon, H: box.H}
			if got := inkedIn(tt, slot); got != want {
				t.Errorf("runs %v, %s: the update has its icon: %v, want %v", runs, name, got, want)
			}
		}
		hidden := func(name, text string) {
			t.Helper()
			settle(tt)
			if tt.HasExactText(text) {
				t.Errorf("%s: the update shows beside a running time", name)
			}
		}
		choose := func(size, group string, details sideDetail) string {
			a.prefs.change(func(p *Prefs) { p.SideSize, p.SideGroup, p.SideDetails = size, group, details.String() })
			return fmt.Sprintf("%s by %s, %s", size, group, details)
		}
		for _, group := range []string{groupFolder, groupNone} {
			for _, size := range []string{sideFull, sideCompact} {
				for _, c := range []struct {
					details sideDetail
					icon    bool
				}{
					{showUpdated, false}, {showUpdated | showElapsed, false}, {showUpdated, false}, {showUpdated | showCreated, true},
					{showUpdated | showExchanges | showContext, false}, {allDetails, true}, {usualDetails, false},
				} {
					name := choose(size, group, c.details)
					if runs && c.details&showElapsed != 0 {
						hidden(name, "Nov 27, 2026")
						continue
					}
					marked(name, "Nov 27, 2026", c.icon)
				}
			}
			// The long title reaches up to the value, which leaves no room for an icon.
			name := choose(sideMinimal, group, allDetails&^showElapsed)
			settle(tt)
			title, box := boxOf(t, tt, a.convs.sessions.Peek()[0].Title), boxOf(t, tt, "Nov 27")
			if !onGuide(title.X+title.W, box.X-headGap) {
				t.Errorf("runs %v, %s: the title ends at %v and the update starts at %v", runs, name, title.X+title.W, box.X)
			}
		}
		if runs {
			name := choose(sideFull, groupNone, usualDetails)
			hidden(name, "Nov 27, 2026")
			list := slices.Clone(a.convs.sessions.Peek())
			list[0].Pause = contract.PausePaused
			a.convs.sessions.hear(list)
			marked(name+", paused", "Nov 27, 2026", false)
		}
	}
}

// A figure that changes and still fits only updates its text: nothing of the
// sidebar is made again.
func TestCardValuesChangeInPlace(t *testing.T) {
	list := []contract.SessionInfo{{ID: "one", Title: "One", Workspace: "/tmp/daily", UpdatedAt: fixedNow.Add(-2 * time.Hour)}}
	a := sideApp(list, Prefs{SideGroup: groupNone})
	tt := ui.NewTester(a.View, sideSnapWidth, sideSnapHeight)
	settle(tt)
	before := tt.Stats().Made
	list = []contract.SessionInfo{list[0]}
	list[0].UpdatedAt = fixedNow.Add(-time.Hour)
	a.convs.sessions.hear(list)
	settle(tt)
	if made := tt.Stats().Made - before; made != 0 || !tt.HasExactText("09:00") || tt.HasExactText("08:00") {
		t.Errorf("a new time made %d elements: %q", made, tt.Texts())
	}
}
