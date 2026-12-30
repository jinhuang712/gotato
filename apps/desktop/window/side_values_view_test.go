package window

import (
	"testing"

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
