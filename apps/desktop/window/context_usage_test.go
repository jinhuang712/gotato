package window

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// With no rates the window shows no cost anywhere; with rates it shows the
// cost of each request and of the conversation.
func TestCostOnlyWithRates(t *testing.T) {
	r := newRig(t)
	cv := r.openPriced()
	r.app.room.overviewShown.Set(true)
	r.app.panes.openInspection(inspectionTarget{card: usageTarget})
	r.tt.Frame()
	if r.shows("$") || r.shows("Cost") {
		t.Fatalf("a cost shows with no rates: %q", r.tt.Texts())
	}
	setCatalogModels(r.app, func(models []contract.ModelInfo) []contract.ModelInfo {
		return append(models, contract.ModelInfo{ID: pricedModel, Rates: &sonnetRates})
	})
	r.tt.Frame()
	total, ok := r.app.usage.spent(cv.live.Peek().Turns())
	if !ok || total <= 0 {
		t.Fatalf("spent = %v %v", total, ok)
	}
	if !r.shows("Cost") || !r.shows(money(total)) {
		t.Errorf("the cost %s does not show: %q", money(total), r.tt.Texts())
	}
	if want := timeline.Cost(timeline.Sum(cv.live.Peek().Turns()), sonnetRates); money(want) != money(total) {
		t.Errorf("the sum of the requests %s is not the cost of the sum %s", money(total), money(want))
	}
}

// The first token of a request is written even under one second, which is
// how long it takes when the prompt is read from the cache.
func TestFirstTokenShowsUnderASecond(t *testing.T) {
	for _, c := range []struct {
		d    time.Duration
		want string
	}{
		{0, ""},
		{999 * time.Microsecond, ""},
		{time.Millisecond, "1 ms"},
		{340 * time.Millisecond, "340 ms"},
		{1640 * time.Millisecond, "1.6s"},
		{75 * time.Second, "1m 15s"},
	} {
		if got := firstToken(c.d); got != c.want {
			t.Errorf("firstToken(%v) = %q, want %q", c.d, got, c.want)
		}
	}
	r := newRig(t)
	cv := r.openPriced()
	r.app.panes.openInspection(inspectionTarget{card: usageTarget})
	r.tt.Frame()
	for _, turn := range cv.live.Peek().Turns() {
		if turn.FirstToken <= 0 || !r.shows(firstToken(turn.FirstToken)) {
			t.Errorf("request %d: first token %v does not show: %q", turn.Number, turn.FirstToken, r.tt.Texts())
		}
	}
}

func TestRequestLabelUsesToolPurposeAndSegment(t *testing.T) {
	turn := timeline.TurnUsage{Number: 7, Origin: timeline.RequestOrigin{
		ToolID: "bash", Recap: "Run the window tests", ToolResults: 2,
	}}
	title, tip := usageIdentity(turn, "7")
	if title != "Run the window tests" || !strings.Contains(tip, "Bash +1") {
		t.Errorf("tool request = %q %q", title, tip)
	}
	turn = timeline.TurnUsage{Origin: timeline.RequestOrigin{Segment: 3}}
	if title, _ := usageIdentity(turn, compactionRow); title != "Compaction · Segment #3" {
		t.Errorf("compaction request = %q", title)
	}
}

func TestUsageOrderAndIdentity(t *testing.T) {
	r := usageRig(t)
	state := r.app.convs.current().state()
	requests := state.Requests()
	original := slices.Clone(requests)
	rows := r.app.usageRows(requests)
	if !slices.Equal(requests, original) {
		t.Fatal("usage display changed request order")
	}
	for i, req := range original {
		cells := rows[len(requests)-i].cells
		cost, ok := r.app.usage.spent([]timeline.TurnUsage{req})
		if !ok || cells[0] != strconv.Itoa(req.Number) || cells[len(cells)-1] != money(cost) {
			t.Fatalf("turn %d with cost %v rendered as %v", req.Number, cost, cells)
		}
	}
	r.app.panes.openInspection(inspectionTarget{card: usageTarget})
	settle(r.tt)
	for _, width := range []float32{1180, 480} {
		r.tt.Resize(width, snapHeight)
		settle(r.tt)
		text := strings.Join(r.tt.Texts(), " ")
		if !strings.Contains(text, "Go on.") || !strings.Contains(text, "chat.go") || !strings.Contains(text, "#8") || strings.Index(text, "#8") >= strings.Index(text, "#1") {
			t.Errorf("missing message or tool identity at %v: %s", width, text)
		}
	}
	if strings.Contains(string(copied(t, r.app, r.app.convs.current())), "Go on.") {
		t.Fatal("report exposed user text")
	}
}
