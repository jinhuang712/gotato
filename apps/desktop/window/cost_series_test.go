package window

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// sameCost reports whether two amounts are the same but for the last bits.
func sameCost(x, y float64) bool { return math.Abs(x-y) < 1e-9 }

// recordCosts is the series of the given steps.
func recordCosts(t *testing.T, steps []costStep) (*costSeries, *conversation) {
	t.Helper()
	a, cv := costViewApp(t, steps)
	return a.usage.costSeriesOf(cv.state().Requests()), cv
}

// content is the amount of a content of a series, 0 for one that is not there.
func (s *costSeries) content(kind int) float64 {
	for _, c := range s.contents {
		if c.kind == kind {
			return c.amount
		}
	}
	return 0
}

// The record adds up as the prototype has it.
func TestCostSeriesOfTheRecord(t *testing.T) {
	series, _ := recordCosts(t, costRecord)
	if !series.priced || len(series.requests) != 24 || series.peak != 10 || money(series.saved.amount) != "$2.05" {
		t.Errorf("%d requests, priced %v, the peak at %d, saved %s", len(series.requests), series.priced, series.peak, series.saved.words())
	}
	if want := (tokenCounts{tokenHit: 773_300, tokenFresh: 84_170, tokenWrite: 50_230, tokenOutput: 22_119}); series.tokens != want {
		t.Errorf("the tokens are %v, want %v", series.tokens, want)
	}
	for kind, want := range [tokenKinds]string{tokenHit: "$0.232", tokenFresh: "$0.253", tokenWrite: "$0.188", tokenOutput: "$0.332"} {
		if got := series.text(series.amounts[kind]); got != want {
			t.Errorf("%s comes to %s, want %s", tokenNames[kind], got, want)
		}
	}
	if got := series.text(series.at(10).amount); got != "$0.139" {
		t.Errorf("the peak is %s", got)
	}
}

// With compactions in the ledger, one of them failed, the total of the view is
// that of the card and of the ledger to the last bit, and the kinds of token,
// the contents and the last running sum add up to it.
func TestCostTotalIsTheCards(t *testing.T) {
	a, cv := costViewApp(t, compactedRecord())
	ledger := cv.state().Requests()
	card := figuresFor(a, ledger)
	spent, _ := a.usage.spent(ledger)
	series := a.usage.costSeriesOf(ledger)
	if !card.known || series.total != card.total || series.total != spent {
		t.Fatalf("the view says %v, the card %v, the ledger %v", series.total, card.total, spent)
	}
	contents, kinds := 0.0, 0.0
	for _, c := range series.contents {
		contents += c.amount
	}
	for _, amount := range series.amounts {
		kinds += amount
	}
	if last := series.at(len(series.requests)); len(series.requests) != 26 || last.sum != series.total || !sameCost(contents, series.total) || !sameCost(kinds, series.total) {
		t.Errorf("%d requests, the last sum %v, contents %v, kinds %v, total %v", len(series.requests), last.sum, contents, kinds, series.total)
	}
	if got, want := series.content(contentCompaction), card.sources[costFromCompaction]; got == 0 || !sameCost(got, want) {
		t.Errorf("the compactions cost %v, the card says %v", got, want)
	}
	// The card has the writes in its input.
	if !sameCost(series.amounts[tokenFresh]+series.amounts[tokenWrite], card.groups[1]) ||
		!sameCost(series.amounts[tokenHit], card.groups[2]) ||
		!sameCost(series.amounts[tokenOutput], card.groups[0]) {
		t.Errorf("the kinds %v are not those of the card %+v", series.amounts, card.groups)
	}
}

// At every request the running sums of the contents add up to that of the whole,
// none falls, and at the last request they are the amounts of the split.
func TestCostContentsRunWithTheTotal(t *testing.T) {
	series, _ := recordCosts(t, compactedRecord())
	var before [contentKinds]float64
	for i, r := range series.requests {
		sum := 0.0
		for kind, amount := range r.contents {
			if sum += amount; amount < before[kind] {
				t.Errorf("at request %d %s falls from %v to %v", i+1, contentNames[kind], before[kind], amount)
			}
		}
		if !sameCost(sum, r.sum) {
			t.Errorf("at request %d the contents add up to %v of %v", i+1, sum, r.sum)
		}
		before = r.contents
	}
	if len(series.contents) != contentKinds || before[contentCompaction] == 0 {
		t.Fatalf("the contents are %+v", series.contents)
	}
	for _, c := range series.contents {
		if c.amount != before[c.kind] {
			t.Errorf("%s ends at %v, the split says %v", c.name, before[c.kind], c.amount)
		}
	}
}

// The split adds up whatever the ledger: with a price tier, no sizes, and sizes
// that outweigh the request.
func TestCostContents(t *testing.T) {
	a := costApp()
	small := models.Usage{InputTokens: 4000, CacheReadTokens: 1000, CacheWriteTokens: 500, OutputTokens: 200}
	large := models.Usage{InputTokens: 9000, CacheReadTokens: 7000, CacheWriteTokens: 100, OutputTokens: 900}
	sized := results(1000, "read", 300, "bash", 100, "read", 100)
	sized.Setup = 200
	heavy := results(1000, "read", 900, "view", 900)
	heavy.User = 100
	said := results(1000, "read", 500)
	said.Setup, said.User = 200, 120
	for name, c := range map[string]struct {
		ledger                             []timeline.TurnUsage
		tools, instructions, history, user float64
		of                                 float64
		listed                             []string
	}{
		"sizes":       {[]timeline.TurnUsage{turnOf(1, "p/alpha", small, sized)}, 0.5, 0.2, 0.3, 0, (2500*3 + 1000*0.3 + 500*3.75) / 1e6, []string{"Read", "Bash"}},
		"user input":  {[]timeline.TurnUsage{turnOf(1, "p/alpha", small, said)}, 0.5, 0.2, 0.18, 0.12, (2500*3 + 1000*0.3 + 500*3.75) / 1e6, []string{"Read"}},
		"no sizes":    {[]timeline.TurnUsage{turnOf(1, "p/alpha", small, nil)}, 0, 0, 1, 0, (2500*3 + 1000*0.3 + 500*3.75) / 1e6, nil},
		"price tier":  {[]timeline.TurnUsage{turnOf(1, "p/beta", large, sized)}, 0.5, 0.2, 0.3, 0, (1900*2 + 7000*0.2 + 100*2.5) / 1e6, []string{"Read", "Bash"}},
		"outweighing": {[]timeline.TurnUsage{turnOf(1, "p/alpha", small, heavy)}, 1, 0, 0, 0, (2500*3 + 1000*0.3 + 500*3.75) / 1e6, []string{"Read", "View"}},
	} {
		series := a.usage.costSeriesOf(c.ledger)
		got := []float64{series.content(contentResults), series.content(contentInstructions), series.content(contentHistory), series.content(contentUser), series.content(contentOutput)}
		want := []float64{c.tools * c.of, c.instructions * c.of, c.history * c.of, c.user * c.of, series.amounts[tokenOutput]}
		if !slices.EqualFunc(got, want, sameCost) {
			t.Errorf("%s: the contents are %v, want %v", name, got, want)
		}
		var listed []string
		for _, content := range series.contents {
			for _, tool := range content.tools {
				listed = append(listed, tool.name)
			}
		}
		if !slices.Equal(listed, c.listed) {
			t.Errorf("%s: the tools are %v, want %v", name, listed, c.listed)
		}
	}
}

// The person's messages and the history come to what they do as one content, at
// every request and to the cent.
func TestCostUserInputAndHistoryAddUp(t *testing.T) {
	a, cv := costViewApp(t, compactedRecord())
	ledger := cv.state().Requests()
	parted := a.usage.costSeriesOf(ledger)
	whole := slices.Clone(ledger)
	for i, turn := range whole {
		if turn.Request != nil {
			sizes := *turn.Request
			sizes.User = 0
			whole[i].Request = &sizes
		}
	}
	joined := a.usage.costSeriesOf(whole)
	if joined.content(contentUser) != 0 || parted.content(contentUser) == 0 || parted.total != joined.total {
		t.Fatalf("user input %v and %v, totals %v and %v", parted.content(contentUser), joined.content(contentUser), parted.total, joined.total)
	}
	for i, r := range parted.requests {
		if both, one := r.contents[contentUser]+r.contents[contentHistory], joined.requests[i].contents[contentHistory]; !sameCost(both, one) || money(both) != money(one) {
			t.Errorf("at request %d the two come to %v, and as one to %v", i+1, both, one)
		}
	}
}

// Many tools end in one row for the rest, and no amount is lost.
func TestCostToolsAreCounted(t *testing.T) {
	split := costSplit{tools: map[string]float64{}}
	sum := 0.0
	for i := range 12 {
		split.tools["server.tool_"+string(rune('a'+i))] = float64(i + 1)
		sum += float64(i + 1)
	}
	rows := split.toolRows()
	if last := rows[len(rows)-1]; len(rows) != toolsShown+1 || last.name != "4 other tools" || last.amount != 1+2+3+4 || contentSum(rows) != sum {
		t.Errorf("the tools are %+v", rows)
	}
}

// Without the rates of one model no amount is made up: the whole view counts
// tokens, and names the model. The request with rates keeps its price.
func TestCostWithoutRates(t *testing.T) {
	a := costApp()
	used := models.Usage{InputTokens: 1000, CacheReadTokens: 600, OutputTokens: 50}
	series := a.usage.costSeriesOf([]timeline.TurnUsage{turnOf(1, "p/alpha", used, nil), turnOf(2, "p/bare", used, nil), {Number: 3}})
	if series.priced || series.total != 2100 || series.text(series.total) != "2,100" || series.saved.known || len(series.requests) != 2 {
		t.Errorf("the series is %+v", series)
	}
	if first, second := priceText(series.at(1)), priceText(series.at(2)); first != "$0.002" || second != notKnown {
		t.Errorf("the requests cost %s and %s", first, second)
	}
	view := &costView{usage: &a.usage}
	if text := view.unpricedText(series.unpriced); !strings.Contains(text, "no rates for bare.") || strings.Contains(text, "alpha") {
		t.Errorf("the view says %q", text)
	}
	if text := view.unpricedText([]string{"", "x", "y"}); !strings.Contains(text, "a model that was not named and 2 other models") {
		t.Errorf("the view says %q", text)
	}
	if none := a.usage.costSeriesOf([]timeline.TurnUsage{{Number: 1}}); len(none.requests) != 0 || none.total != 0 || len(newCostPlot(none).columns(500)) != 0 {
		t.Errorf("a reply not answered yet is a request: %+v", none)
	}
}

// The list has the newest or the highest first, and what costs the same keeps
// its order.
func TestCostOrder(t *testing.T) {
	series, _ := recordCosts(t, costRecord)
	if got := series.newestFirst(); got[0] != 24 || got[23] != 1 {
		t.Errorf("newest first is %v", got)
	}
	if got := series.highestFirst()[:4]; !slices.Equal(got, []int{10, 20, 16, 4}) {
		t.Errorf("highest first is %v", got)
	}
}

// A request has the name of the person's message, of the purpose of the tool
// call before it, or of what the call was made with.
func TestCostNames(t *testing.T) {
	series, cv := recordCosts(t, compactedRecord())
	for place, want := range map[int]string{
		1: draftPrompt, 2: "Read · window/draft.go", 5: `rg -n "restoreDraft" apps/desktop`, 10: raceCommand,
		11: "Compaction · Segment #1", 12: "Read · window/session.go", 16: "Review the draft persistence issue",
		17: "Web search · macOS text input restoration", 19: "Compaction (failed)", 22: "Run all desktop checks", 26: "Check that Escape keeps my draft",
	} {
		if got := costNameOf(cv.state().Items(), series.at(place)); got.title != want || got.mark == nil {
			t.Errorf("request %d is named %q, want %q", place, got.title, want)
		}
	}
	if got := costNameOf(cv.state().Items(), series.at(2)).full; got != "Read · /dev/gotato/window/draft.go" {
		t.Errorf("in full the name is %q", got)
	}
}

// A name that is not known is not guessed.
func TestCostNamesThatAreNotKnown(t *testing.T) {
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	bash := func(after time.Duration, command string) *timeline.Item {
		return &timeline.Item{Kind: timeline.ItemTool, At: at.Add(after), Tool: &timeline.ToolCall{ToolID: contract.ToolBash, Summary: command}}
	}
	request := func(results int, tool string) costRequest {
		return costRequest{after: at, turn: timeline.TurnUsage{Number: 2, StartedAt: at.Add(time.Minute), Origin: timeline.RequestOrigin{ToolID: tool, ToolResults: results}}}
	}
	for name, c := range map[string]struct {
		items   []*timeline.Item
		request costRequest
		want    string
	}{
		"nothing":           {nil, request(0, ""), triggerUnknown},
		"unnamed results":   {nil, request(2, ""), "2 tool results"},
		"no such call":      {nil, request(1, contract.ToolBash), "Bash"},
		"an earlier call":   {[]*timeline.Item{bash(-time.Second, "ls")}, request(1, contract.ToolBash), "Bash"},
		"a later call":      {[]*timeline.Item{bash(2*time.Minute, "ls")}, request(1, contract.ToolBash), "Bash"},
		"one call":          {[]*timeline.Item{bash(time.Second, "ls")}, request(1, contract.ToolBash), "ls"},
		"calls that differ": {[]*timeline.Item{bash(time.Second, "ls"), bash(time.Second, "pwd")}, request(2, contract.ToolBash), "Bash +1"},
	} {
		if got := costNameOf(c.items, c.request).title; got != c.want {
			t.Errorf("%s: the request is named %q, want %q", name, got, c.want)
		}
	}
}

// Requests with too little room share a bar, which shows the highest of them,
// and every place keeps its own point on the axis.
func TestCostPlotShares(t *testing.T) {
	series, _ := recordCosts(t, manyCosts(2000))
	plot := newCostPlot(series)
	columns := plot.columns(800)
	if len(columns) > 800/barLeast+1 || !slices.Contains(columns, series.peak) || !slices.IsSorted(columns) {
		t.Errorf("%d bars, with the peak: %v", len(columns), slices.Contains(columns, series.peak))
	}
	if n := len(series.requests); plot.place(0) != 1 || plot.place(1) != n || plot.place(-1) != 1 || plot.place(0.5) != n/2+1 {
		t.Errorf("the places are %d, %d and %d", plot.place(0), plot.place(1), plot.place(0.5))
	}
	record, _ := recordCosts(t, costRecord)
	few := newCostPlot(record)
	if got := few.columns(800); len(got) != 24 {
		t.Errorf("24 requests have %d bars", len(got))
	}
	for _, c := range []struct{ from, by, want int }{{0, -1, 23}, {0, 1, 24}, {1, -1, 1}, {5, 1, 6}} {
		if got := few.step(c.from, c.by); got != c.want {
			t.Errorf("a step of %d from %d goes to %d, want %d", c.by, c.from, got, c.want)
		}
	}
}

// The axis says when requests started: the clock within a day, the day over
// several, and the place while a time is not known.
func TestCostAxis(t *testing.T) {
	labels := func(series *costSeries, width float32) []string {
		var out []string
		for _, tick := range newCostPlot(series).labels(width, time.UTC) {
			out = append(out, tick.Label)
		}
		return out
	}
	series, _ := recordCosts(t, costRecord)
	if got := labels(series, 840); !slices.Equal(got, []string{"09:12", "09:17", "09:22", "09:27", "09:32", "09:35"}) {
		t.Errorf("the axis says %v", got)
	}
	long, _ := recordCosts(t, manyCosts(2000))
	if got := labels(long, 840); !slices.Equal(got, []string{"Dec 14", "Dec 15"}) {
		t.Errorf("over two days the axis says %v", got)
	}
	series.requests[3].turn.StartedAt = time.Time{}
	if got := labels(series, 840); got[0] != "1" || got[len(got)-1] != "24" {
		t.Errorf("without a time the axis says %v", got)
	}
}

func TestMoneyTicks(t *testing.T) {
	for v, want := range map[float64]string{0: "$0", 0.05: "$0.05", 0.15000000000000002: "$0.15", 0.125: "$0.125", 0.002: "$0.002", 1.5: "$1.50", 5: "$5.00", 20: "$20", 12.5: "$12.50"} {
		if got := moneyTick(v); got != want {
			t.Errorf("%v is written %q, want %q", v, got, want)
		}
	}
}

// Each amount an axis names reads otherwise than the others, however little a
// conversation cost.
func TestAmountTicksDiffer(t *testing.T) {
	series, _ := recordCosts(t, costRecord)
	for highest := 1e-7; highest < 1000; highest *= 1.7 {
		for _, count := range []int{costSumTicks, costBarTicks} {
			seen := map[string]bool{}
			for _, tick := range amountTicks(newCostPlot(series).scale(highest), count) {
				if v, err := strconv.ParseFloat(tick.Label[1:], 64); err != nil || seen[tick.Label] || (v == 0) != (tick.At == 0) {
					t.Errorf("up to $%.8f the axis says %q at %v, twice or not as it is: %v", highest, tick.Label, tick.At, seen)
				}
				seen[tick.Label] = true
			}
		}
	}
}
