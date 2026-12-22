package window

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestOverviewCollapseKeepsSourceCardInView(t *testing.T) {
	r := usageRig(t)
	const height = 380
	r.tt.Resize(snapWidth+overviewWidth, height)
	settle(r.tt)

	const label = "Sources card"
	if box, ok := r.tt.Find(label); ok && box.Y < height {
		t.Fatalf("source card starts in view at %v", box)
	}
	r.tt.Scroll(ui.Point{X: snapWidth + overviewWidth/2, Y: height / 2}, 0, height)
	settle(r.tt)
	before := r.mustFind(label)
	if err := r.tt.Click(label); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if err := r.tt.Focus(label); err == nil {
		t.Fatal("source card can take keyboard focus during inspection")
	}
	if err := r.tt.Click(label); err == nil {
		t.Fatal("source card can be clicked during inspection")
	}
	if err := r.tt.Click("Collapse to card"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if after, ok := r.tt.Find(label); !ok || after.Y != before.Y {
		t.Fatalf("source card after collapse at %v (found %t), want %v", after, ok, before)
	}
}

func TestOverviewReturnsFromMCPServers(t *testing.T) {
	r := newRig(t)
	r.daemon.mcp.mu.Lock()
	r.daemon.mcp.list = mcpPictured()
	r.daemon.mcp.mu.Unlock()
	r.openPriced()
	r.app.overviewShown.Set(true)
	r.untilShows("MCP servers card")
	const height = 335
	r.tt.Resize(snapWidth+overviewWidth, height)
	settle(r.tt)
	r.tt.Scroll(ui.Point{X: snapWidth + overviewWidth/2, Y: height / 2}, 0, height*2)
	settle(r.tt)
	const label = "MCP servers card"
	before := edgeOf(t, r.tt, label)
	if err := r.tt.Click(label); err != nil {
		t.Fatal(err)
	}
	r.untilShows("Manage in Settings")
	if r.shows(label) {
		t.Fatalf("expected the servers of the conversation: %q", r.tt.Texts())
	}
	r.tt.Scroll(ui.Point{X: snapWidth / 2, Y: height / 2}, 0, height*2)
	settle(r.tt)
	r.click("Manage in Settings", func() bool { return r.shows("Context usage") })
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	if after := edgeOf(t, r.tt, label); after.Y != before.Y {
		t.Fatalf("MCP after its servers and Settings at %v, want %v", after, before)
	}
}

func TestContextShortcutFromExpandedCard(t *testing.T) {
	r := usageRig(t)
	if err := r.tt.Click("Files card"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	r.tt.Key(ui.Cmd|ui.Shift, ui.KeyI)
	settle(r.tt)
	if !r.shows("Breakdown") || r.shows("Files card") {
		t.Fatal("the Context shortcut should open Context in one press from an expanded card")
	}
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	if !r.shows("Files card") || r.shows("Collapse to card") {
		t.Fatal("Escape should return to the conversation")
	}
}

func TestInspectionRowActionsStayWithItem(t *testing.T) {
	for _, item := range []struct{ card, name, action, value string }{
		{cardFiles, "costs.csv, spreadsheets", "Copy path", "/Users/sam/dev/gotato/data/costs.csv"},
		{cardExtensions, "invoice-check, skills", "Copy name", "invoice-check"},
		{cardSources, "Invoice rules, web pages", "Copy address", "https://tax.example.com/invoice-rules"},
		{cardTasks, "npm run dev, running", "Copy command", "npm run dev"},
	} {
		r := usageRig(t)
		r.app.openInspection(inspectionTarget{card: item.card})
		settle(r.tt)
		if err := r.tt.RightClick(item.name); err != nil {
			t.Fatal(err)
		}
		settle(r.tt)
		if !r.shows(item.action) || r.shows("Move over the composer") || r.shows("Medium") {
			t.Errorf("%s menu should show row actions without hidden card controls", item.card)
		}
		if err := r.tt.Click(item.action); err != nil {
			t.Fatal(err)
		}
		settle(r.tt)
		if r.tt.Clipboard() != item.value || !r.shows("Collapse to card") {
			t.Errorf("%s copied %q or closed its inspection", item.action, r.tt.Clipboard())
		}
	}
}

func TestExpandedProgressHeaderOnlyCollapses(t *testing.T) {
	r := usageRig(t)
	r.app.openInspection(inspectionTarget{card: cardProgress})
	settle(r.tt)
	if _, ok := r.tt.Find("Copy checklist"); ok {
		t.Errorf("the header copies: %q", r.tt.Texts())
	}
	if err := r.tt.Click("Collapse to card"); err != nil {
		t.Fatal(err)
	}
}

// An expanded chart should have enough vertical range to read the points,
// both when it sits above the metrics and when it sits beside them.
func TestExpandedMeasurementScale(t *testing.T) {
	for _, tc := range []struct{ card, curve string }{{cardCache, "Hit rate chart"}, {cardSpeed, "Output speed chart"}} {
		r := usageRig(t)
		r.app.openInspection(inspectionTarget{card: tc.card})
		for _, width := range []float32{1280, 480} {
			r.tt.Resize(width, snapHeight)
			settle(r.tt)
			if box := r.mustFind(tc.curve); box.H <= curveTall || box.X+box.W > width {
				t.Errorf("%s at %v is still card-sized or clipped: %v", tc.card, width, box)
			}
		}
	}
}

func TestExpandedUsageFillsColumn(t *testing.T) {
	r := usageRig(t)
	r.app.openInspection(inspectionTarget{card: usageTarget})
	settle(r.tt)
	request, cost := r.mustFind("Request"), r.mustFind("Cost")
	if width := cost.X + cost.W - request.X; width < contextMaxWidth-2*contextPad-1 {
		t.Fatalf("ledger width %v, want the width of the inspection", width)
	}
}

func TestExpandedCounts(t *testing.T) {
	for _, tc := range []struct{ card, count string }{
		{cardFiles, "14 files"}, {cardExtensions, "4 skills"}, {cardSources, "8 sources"}, {cardTasks, "1 task"}, {cardChanged, "1 file"},
	} {
		r := usageRig(t)
		r.app.openInspection(inspectionTarget{card: tc.card})
		settle(r.tt)
		if !r.shows(tc.count) {
			t.Errorf("%s has no total %s", tc.card, tc.count)
		}
	}
}

func TestUsageColumnsAtNarrowWidth(t *testing.T) {
	r := usageRig(t)
	r.app.openInspection(inspectionTarget{card: usageTarget})
	for _, w := range []float32{480, 1200} {
		r.tt.Resize(w, snapHeight)
		settle(r.tt)
		cost := r.mustFind("Cost")
		if cost.X+cost.W > w-contextPad-contextInset+1 {
			t.Errorf("rightmost usage column at %v, outside %v", cost, w)
		}
		if w > columnWidth && !r.shows("First token") {
			t.Error("wide table did not restore full headings")
		}
	}
}
