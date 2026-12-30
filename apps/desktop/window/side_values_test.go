package window

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/harness/contract"
)

func TestSidebarDatesAndRunTimeAreIndependent(t *testing.T) {
	a := cardApp(t, Prefs{})
	list := a.convs.sessions.Peek()[:1]
	list[0].UpdatedAt = fixedNow.Add(-time.Minute)
	list[0].CreatedAt = fixedNow.Add(-5 * day)
	a.convs.sessions.hear(list)
	tt := ui.NewTester(a.View, sideSnapWidth, sideSnapHeight)
	settle(tt)
	want := func(values ...string) {
		t.Helper()
		for _, v := range values {
			if !tt.HasExactText(v) {
				t.Errorf("missing %q in %q", v, tt.Texts())
			}
		}
	}
	gone := func(why string, values ...string) {
		t.Helper()
		for _, v := range values {
			if tt.HasExactText(v) {
				t.Errorf("%s left %q in %q", why, v, tt.Texts())
			}
		}
	}
	want("2 min")
	gone("a running time", "09:59")
	set := func(choice string) {
		t.Helper()
		a.prefs.change(func(p *Prefs) {
			if !setSetting(p, "side_details", choice) {
				t.Fatalf("invalid details %q", choice)
			}
		})
		settle(tt)
	}
	set("running,created,updated")
	want("2 min", "Nov 25, 2026")
	gone("a running time", "09:59")
	set("created,updated")
	want("09:59", "Nov 25, 2026")
	gone("disabling the running time", "2 min")
	set("created")
	want("Nov 25, 2026")
	gone("disabling the times", "2 min", "09:59")
	set("running,updated")
	want("2 min")
	list[0].Pause = contract.PausePaused
	a.convs.sessions.hear(list)
	settle(tt)
	want("09:59")
	gone("a pause", "2 min")
}

// Only Created has an icon when the timer hides an identical update date.
// The tooltip and accessible description retain both timestamps.
func TestSidebarRunTimeSplitsASharedDate(t *testing.T) {
	const shared, exact = "Nov 27, 2026", "Last updated Fri, Nov 27, 2026, 10:00\nCreated Fri, Nov 27, 2026, 09:00"
	a := cardApp(t, Prefs{SideDetails: "running,updated,created"})
	list := a.convs.sessions.Peek()[:1]
	list[0].UpdatedAt, list[0].CreatedAt = fixedNow.Add(-3*day), fixedNow.Add(-3*day-time.Hour)
	a.convs.sessions.hear(list)
	tt := ui.NewTester(a.View, sideSnapWidth, sideSnapHeight)
	check := func(name string, icons int) {
		t.Helper()
		settle(tt)
		box := boxOf(t, tt, shared)
		for i := range 2 {
			slot := ui.Rect{X: box.X - float32((i+1)*(valueIcon+valueGap)), Y: box.Y, W: valueIcon, H: box.H}
			if got := inkedIn(tt, slot); got != (i < icons) {
				t.Errorf("%s: icon %d from the date shows: %v", name, i+1, got)
			}
		}
		cards := tt.AccessAll()
		at := slices.IndexFunc(cards, func(i ui.AccessInfo) bool { return i.Role == ui.RoleButton && strings.Contains(i.Name, list[0].Title) })
		if at < 0 {
			t.Fatalf("%s: no card in %+v", name, cards)
		}
		if card := cards[at]; strings.Count(card.Name, shared) != 1 || !strings.Contains(card.Description, exact) {
			t.Errorf("%s: the card reads %q, %q", name, card.Name, card.Description)
		}
	}
	check("running", 1)
	list = slices.Clone(list)
	list[0].Pause = contract.PausePaused
	a.convs.sessions.hear(list)
	check("paused", 2)
}

func TestSidebarCalendarRollsOverInLocalTime(t *testing.T) {
	zone := time.FixedZone("Singapore", 8*60*60)
	start := time.Date(2026, 12, 31, 23, 58, 0, 0, zone)
	a := sideApp([]contract.SessionInfo{{ID: "one", Title: "Cross midnight", UpdatedAt: start.Add(-5 * time.Minute).UTC()}}, Prefs{})
	tt := ui.NewTesterWith(onTesterClock(a), sideSnapWidth, sideSnapHeight, ui.TesterOptions{Now: start})
	tt.Advance(time.Second)
	if !tt.HasExactText("23:53") {
		t.Fatalf("before midnight %q", tt.Texts())
	}
	tt.Advance(2 * time.Minute)
	if !tt.HasExactText("Dec 31, 2026") {
		t.Errorf("after midnight %q", tt.Texts())
	}
}

func TestSidebarSameDayAndAbsentValues(t *testing.T) {
	s := contract.SessionInfo{CreatedAt: fixedNow.Add(-3 * day), UpdatedAt: fixedNow.Add(-3*day + time.Hour)}
	c := cardSource{session: s, details: allDetails, now: fixedNow}
	f := c.facts(sideCompact)
	if f.values.n != 1 || f.values.items[0].kind != showCreated|showUpdated || !strings.Contains(f.described(), "11:00") || !strings.Contains(f.described(), "10:00") {
		t.Fatalf("shared date lost a time or invented a reading: %q", f.described())
	}
	c.state = cardRunning
	if v := c.values(sideMinimal); v.n != 2 || v.items[0].kind != showUpdated || v.items[0].text != "Nov 27" {
		t.Errorf("unknown Run start: %+v", v)
	}
}
