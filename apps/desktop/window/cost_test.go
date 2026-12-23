package window

import (
	"math"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// The models of the cost and cache tests: a flat-priced one, one priced by the
// size of the prompt, and one with no rates. alpha keeps its cache an hour,
// beta does not say.
var (
	alphaRates = contract.Rates{Input: 3, CacheRead: 0.3, CacheWrite: 3.75, Output: 15}
	betaRates  = contract.Rates{Input: 1, CacheRead: 0.1, CacheWrite: 1.25, Output: 5, Tiers: []contract.RateTier{
		{AboveTokens: 5000, Input: 2, CacheRead: 0.2, CacheWrite: 2.5, Output: 10},
	}}
)

// costApp is an App whose catalog holds the three models of the tests.
func costApp() *App {
	a := sampleApp()
	a.catalog.hear(contract.Catalog{Models: []contract.ModelInfo{
		{ID: "p/alpha", Rates: &alphaRates, CacheMinutes: 60},
		{ID: "p/beta", Rates: &betaRates},
		{ID: "p/bare"},
	}})
	return a
}

// turnOf is a Turn's request.
func turnOf(number int, model string, u models.Usage, request *timeline.RequestTokens) timeline.TurnUsage {
	return timeline.TurnUsage{Number: number, Model: model, Usage: u, Request: request}
}

// results names a request of total tokens that holds results of Tools.
func results(total int, pairs ...any) *timeline.RequestTokens {
	r := &timeline.RequestTokens{Total: total}
	for i := 0; i < len(pairs); i += 2 {
		r.Results = append(r.Results, timeline.ToolTokens{Tool: pairs[i].(string), Tokens: pairs[i+1].(int)})
	}
	return r
}

func costSum(shares []float64) float64 {
	total := 0.0
	for _, s := range shares {
		total += s
	}
	return total
}

// figuresFor is what the card shows of requests.
func figuresFor(a *App, requests []timeline.TurnUsage) costFigures {
	return a.usage.costSeriesOf(requests).figures()
}

// The cost of a request is shared out by the estimated tokens of its parts,
// and a compaction's request is the compaction's whole.
func TestCostSplitsBySourceAndKind(t *testing.T) {
	a := costApp()
	all := models.Usage{InputTokens: 1000, CacheReadTokens: 600, CacheWriteTokens: 200, OutputTokens: 100}
	requests := []timeline.TurnUsage{
		turnOf(1, "p/alpha", all, results(1000, "view", 100, "read", 200, "bash", 50, "web_fetch", 50, "web_search", 50, "grep", 100)),
		{Model: "p/alpha", Usage: models.Usage{InputTokens: 2000, OutputTokens: 300}},
	}
	got := figuresFor(a, requests)
	if !got.known {
		t.Fatal("cost not known")
	}
	input := (200*3 + 200*3.75 + 600*0.3) / 1e6
	output := 100 * 15.0 / 1e6
	compaction := (2000*3 + 300*15.0) / 1e6
	// The output, the input and the cached input, and the sources in the order of the card.
	wantKinds := []float64{output + 300*15.0/1e6, (200*3+200*3.75)/1e6 + 2000*3.0/1e6, 600 * 0.3 / 1e6}
	wantSources := []float64{output + input*0.55, input * 0.1, input * 0.2, input * 0.05, input * 0.1, compaction}
	for name, c := range map[string]struct{ got, want []float64 }{"kinds": {got.groups[:], wantKinds}, "sources": {got.sources[:], wantSources}} {
		if len(c.got) != len(c.want) {
			t.Fatalf("%s = %+v, want %+v", name, c.got, c.want)
		}
		for i := range c.want {
			if math.Abs(c.got[i]-c.want[i]) > 1e-12 {
				t.Errorf("%s[%d] = %+v, want %+v", name, i, c.got[i], c.want[i])
			}
		}
	}
}

// Whatever the requests, the kinds add up to the total and so do the sources,
// and the total is what spent says: with several models, a price tier, a
// request with no parts, parts that outweigh the request, and a compaction.
func TestCostKindsAndSourcesAddUpToTheTotal(t *testing.T) {
	a := costApp()
	small := models.Usage{InputTokens: 4000, CacheReadTokens: 1000, CacheWriteTokens: 500, OutputTokens: 200}
	large := models.Usage{InputTokens: 9000, CacheReadTokens: 7000, CacheWriteTokens: 100, OutputTokens: 900}
	for name, requests := range map[string][]timeline.TurnUsage{
		"one model":   {turnOf(1, "p/alpha", small, results(3000, "read", 1000))},
		"two models":  {turnOf(1, "p/alpha", small, results(3000, "bash", 500)), turnOf(2, "p/beta", large, results(8000, "view", 100, "web_search", 2000))},
		"price tier":  {turnOf(1, "p/beta", small, nil), turnOf(2, "p/beta", large, results(9000, "read", 4500, "bash", 4500))},
		"no parts":    {turnOf(1, "p/alpha", small, nil), turnOf(2, "p/alpha", large, &timeline.RequestTokens{})},
		"outweighing": {turnOf(1, "p/alpha", small, results(1000, "read", 900, "view", 900))},
		"compaction": {
			turnOf(1, "p/alpha", small, results(3000, "read", 300)),
			{Model: "p/beta", Usage: large},
			turnOf(2, "p/beta", large, results(8000, "view", 800)),
			{Model: "p/alpha", Usage: small},
		},
		"nothing used yet": {turnOf(1, "p/bare", models.Usage{}, nil), turnOf(2, "p/alpha", small, nil)},
	} {
		got := figuresFor(a, requests)
		want, known := a.usage.spent(requests)
		if !got.known || !known {
			t.Errorf("%s: cost known %v, spent known %v", name, got.known, known)
			continue
		}
		if got.total != want {
			t.Errorf("%s: total %v, spent %v", name, got.total, want)
		}
		if k := costSum(got.groups[:]); math.Abs(k-want) > 1e-12 {
			t.Errorf("%s: kinds add up to %v, want %v", name, k, want)
		}
		if s := costSum(got.sources[:]); math.Abs(s-want) > 1e-12 {
			t.Errorf("%s: sources add up to %v, want %v", name, s, want)
		}
		if got.sources[costFromConversation] == 0 && name != "compaction" {
			t.Errorf("%s: sources = %+v", name, got.sources)
		}
	}
}

// rowNames are the names of the rows of a card.
func rowNames(rows []tableRow) []string {
	var names []string
	for _, row := range rows {
		names = append(names, row.name)
	}
	return names
}

// A source that cost nothing is left out, and the order is the card's.
func TestCostSourcesKeepTheirOrder(t *testing.T) {
	a := costApp()
	u := models.Usage{InputTokens: 1000, OutputTokens: 10}
	kinds, sources := a.cards.costRows(figuresFor(a, []timeline.TurnUsage{
		{Model: "p/alpha", Usage: u},
		turnOf(1, "p/alpha", u, results(1000, "web_fetch", 500, "view", 250)),
	}))
	if got, want := rowNames(sources), []string{"Conversation", "Images", "Web", "Compaction"}; !slices.Equal(got, want) {
		t.Errorf("sources = %v, want %v", got, want)
	}
	if got := rowNames(kinds); !slices.Equal(got, []string{"Output", "Input", "Cached"}) {
		t.Errorf("kinds = %v", got)
	}
}

// The cost is not known while a request that used tokens has no rates, nor
// before any request used any.
func TestCostIsNotKnownWithoutRates(t *testing.T) {
	a := costApp()
	used := models.Usage{InputTokens: 10, OutputTokens: 1}
	for name, requests := range map[string][]timeline.TurnUsage{
		"none":          nil,
		"no tokens":     {turnOf(1, "p/alpha", models.Usage{}, nil)},
		"no rates":      {turnOf(1, "p/alpha", used, nil), turnOf(2, "p/bare", used, nil)},
		"unknown model": {turnOf(1, "elsewhere", used, nil)},
	} {
		if figuresFor(a, requests).known {
			t.Errorf("%s: the cost is known", name)
		}
	}
}
