package window

import (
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
	want("2 min", "09:59")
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
	want("2 min", "09:59", "Nov 25, 2026")
	set("created")
	want("Nov 25, 2026")
	if tt.HasExactText("2 min") || tt.HasExactText("09:59") {
		t.Error("disabling time fields left them on the card")
	}
	set("running")
	want("2 min")
	list[0].Pause = contract.PausePaused
	a.convs.sessions.hear(list)
	settle(tt)
	if tt.HasExactText("2 min") {
		t.Error("a paused task still shows a running timer")
	}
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
	if f.values.n != 1 || f.values.items[0].kind != showCreated|showUpdated || !strings.Contains(f.tip(), "11:00") || !strings.Contains(f.tip(), "10:00") {
		t.Fatalf("shared date lost a time or invented a reading: %q", f.tip())
	}
	c.state = cardRunning
	if v := c.values(sideMinimal); v.n != 2 || v.items[0].kind != showUpdated || v.items[0].text != "Nov 27" {
		t.Errorf("unknown Run start: %+v", v)
	}
}
