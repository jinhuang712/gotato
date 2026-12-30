package window

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Exercise every combination against the same long-lived session. The
// measured height is used by both automatic sizing and folder dragging.
func TestSidebarDetailsFit(t *testing.T) {
	a := sideApp([]contract.SessionInfo{{
		ID: "long", Title: "核对项目月度支出和报销记录的完整性", Workspace: "/tmp/daily", Model: "demo/main",
		UpdatedAt: fixedNow.Add(-3 * day), CreatedAt: fixedNow.Add(-390 * day),
		Last: lastRun("completed", 3*day),
	}}, Prefs{SideFit: true})
	a.catalog.hear(contract.Catalog{Models: []contract.ModelInfo{{ID: "demo/main", WindowTokens: 100000}}})
	a.side.readings.keep("long", reading{at: fixedNow.Add(-3 * day), exchanges: 1234, tokens: 87000}, a.convs.sessions.Peek())
	side := drawSide(t, a, sideSnapHeight)
	for _, size := range sideSizes {
		for choice := sideDetail(0); choice <= allDetails; choice++ {
			a.prefs.change(func(p *Prefs) { p.SideSize = size.value; p.SideDetails = choice.String() })
			settle(side.Tester)
			_, drawn := side.list()
			if diff := side.reckoned().others[0] - drawn; diff > fitSlack || diff < -fitSlack {
				t.Fatalf("%s %s: row height off by %v", size.value, choice, diff)
			}
			if size.value == sideMinimal {
				continue
			}
			if choice&(showExchanges|showContext) == showExchanges|showContext {
				count, _ := side.Find("1,234")
				share, _ := side.Find("87%")
				if count.Y != share.Y {
					t.Fatalf("%s %s: exchange count and context split across rows", size.value, choice)
				}
			}
			for text, flag := range map[string]sideDetail{"1,234": showExchanges, "87%": showContext, "Nov 27, 2026": showUpdated, "Nov 5, 2025": showCreated} {
				box, ok := side.Find(text)
				if ok != (choice&flag != 0) || ok && box.X+box.W > sidebarWidth-sidePad-rowPad+1 {
					t.Fatalf("%s %s: %s at %v in %q", size.value, choice, text, box, side.Texts())
				}
			}
		}
	}
}

// A date and two common readings fit in one row. Crossing ten exchanges or
// ten percent doesn't move the columns of the figures beside the date.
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
	find := func(text string) ui.Rect {
		t.Helper()
		box, ok := side.Find(text)
		if !ok {
			t.Fatalf("missing %q in %q", text, side.Texts())
		}
		return box
	}
	short, long := find("6"), find("18")
	low, high := find("7%"), find("52%")
	if short.Y != find("Nov 27, 2026").Y || long.Y != find("Nov 26, 2026").Y || short.Y != low.Y || long.Y != high.Y {
		t.Error("the figures left the date's row")
	}
	if short.X != long.X || low.X != high.X {
		t.Errorf("misaligned readings: %v %v, %v %v", short, long, low, high)
	}
}
