package window

import (
	"math"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// The record splits as the prototype has it, and shows no kind for writes that
// were not reported.
func TestCacheSeriesOfTheRecord(t *testing.T) {
	shown := recordCache(t, recordInputs()).within(0)
	if shown.tokens.input() != 874_054 || shown.tokens[tokenHit] != 710_144 || shown.tokens[tokenFresh] != 163_910 || rateText(shown.rate()) != "81.2%" {
		t.Errorf("the record splits as %+v of %d", shown.tokens, shown.tokens.input())
	}
	if got, want := numbers(shown.missed), []int{7, 28, 33, 41, 50, 55, 60}; !slices.Equal(got, want) {
		t.Errorf("misses %v, want %v", got, want)
	}
	if first := shown.missed[0]; first.why != whyCompact || rateText(first.before) != "88.9%" || rateText(first.rate()) != "26.3%" {
		t.Errorf("the first miss is %+v", first)
	}
	if got := shown.kinds(); !slices.Equal(got, []tokenKind{tokenHit, tokenFresh}) {
		t.Errorf("the view shows the kinds %v", got)
	}
}

// Every band stands on the one under it, and the outer edge is the whole input.
func TestCacheStack(t *testing.T) {
	inputs := []models.Usage{{InputTokens: 1000, CacheWriteTokens: 700}, {InputTokens: 2000, CacheReadTokens: 600}, {InputTokens: 4000, CacheReadTokens: 1900, CacheWriteTokens: 1500}}
	plot := newCachePlot(recordCache(t, inputs).within(0))
	if !slices.Equal(plot.kinds(), []tokenKind{tokenHit, tokenWrite, tokenFresh}) {
		t.Fatalf("the view shows the kinds %v", plot.kinds())
	}
	for i, want := range [][inputKinds]uint64{{1000, 1000, 300}, {2000, 1400, 1400}, {4000, 2100, 600}} {
		for kind, level := range want {
			if got := plot.replies[i].level(tokenKind(kind)); got != level {
				t.Errorf("reply %d, %s: the edge is at %d, want %d", i+1, tokenNames[kind], got, level)
			}
			if y := plot.bands[kind].ys[i]; math.Abs(float64(y-plot.scale.At(float64(level)))) > 1e-6 {
				t.Errorf("reply %d, %s: the band is drawn at %v", i+1, tokenNames[kind], y)
			}
		}
	}
	if plot.bands[tokenFresh].floor != nil || &plot.bands[tokenHit].floor[0] != &plot.bands[tokenWrite].ys[0] {
		t.Error("the bands do not stand on each other")
	}
	if none := newCachePlot(recordCache(t, recordInputs()).within(0)); none.bands[tokenWrite] != nil || &none.bands[tokenHit].floor[0] != &none.bands[tokenFresh].ys[0] {
		t.Error("a band stands for writes that no reply reported")
	}
}

// A range sums up its own replies, and a miss at its start is judged by the
// reply before the range.
func TestCacheWithin(t *testing.T) {
	series := recordCache(t, recordInputs())
	shown := series.within(18)
	if got := numbers(shown.missed); shown.replies[0].turn.Number != 50 || !slices.Equal(got, []int{50, 55, 60}) || rateText(shown.missed[0].before) != "90.7%" {
		t.Errorf("the last 18 replies start at %d and missed %v", shown.replies[0].turn.Number, got)
	}
	last := series.within(5)
	read, input := uint64(20992+22400+24448+25856+27776), uint64(22483+24452+25928+27836+30565)
	if last.tokens.input() != input || last.rate() != float64(read)/float64(input) || len(last.missed) != 0 {
		t.Errorf("the last 5 replies hold %d at %v, with %d misses", last.tokens.input(), last.rate(), len(last.missed))
	}
	if all := series.within(200); len(all.replies) != 67 {
		t.Errorf("a range longer than the conversation holds %d replies", len(all.replies))
	}
}

// The request of a compaction and a reply not answered yet are no replies, and a
// conversation that used no cache says so.
func TestCacheSeriesLeavesOut(t *testing.T) {
	a := costApp()
	requests := []timeline.TurnUsage{
		cachedTurn(turnSpec{number: 1, model: "p/alpha", input: 1000, write: 900}), {Model: "p/alpha", Usage: models.Usage{InputTokens: 5000, CacheReadTokens: 4000}},
		cachedTurn(turnSpec{number: 2, model: "p/alpha", minutes: 1, input: 1000}), {Number: 3},
	}
	series := a.usage.cacheSeriesOf(requests)
	if got := numbers(series.replies); !slices.Equal(got, []int{1, 2}) || series.replies[1].why != whyCompact {
		t.Errorf("the replies are %v, and the last missed because %q", got, missWords[series.replies[1].why])
	}
	if none := a.usage.cacheSeriesOf([]timeline.TurnUsage{cachedTurn(turnSpec{number: 1, model: "p/alpha", input: 1000})}); none.used || !series.used {
		t.Error("the series does not say whether the cache was used")
	}
	if empty := newCachePlot(a.usage.cacheSeriesOf(nil).within(0)); empty.number(0.5) != 0 || empty.rate() != 0 {
		t.Error("no replies have a reply under the pointer")
	}
}

// The pointer is on the nearest reply, and a step goes to the next one, from the
// last without a cursor, and stops at the ends of the range.
func TestCachePlotCursor(t *testing.T) {
	plot := newCachePlot(recordCache(t, recordInputs()).within(5))
	for f, want := range map[float32]int{-1: 63, 0: 63, 0.3: 64, 0.5: 65, 2: 67} {
		if got := plot.number(f); got != want {
			t.Errorf("at %v is reply %d, want %d", f, got, want)
		}
	}
	for _, c := range []struct{ from, by, want int }{{0, -1, 66}, {0, 1, 67}, {63, -1, 63}, {64, 1, 65}, {12, -1, 66}} {
		if got := plot.step(c.from, c.by); got != c.want {
			t.Errorf("a step of %d from %d goes to %d, want %d", c.by, c.from, got, c.want)
		}
	}
}

func TestTokenTicks(t *testing.T) {
	for n, want := range map[float64]string{0: "0", 500: "500", 2000: "2k", 2500: "2.5k", 30000: "30k", 2_000_000: "2M"} {
		if got := tokenTick(n); got != want {
			t.Errorf("%v is written %q, want %q", n, got, want)
		}
	}
}

// A compaction's request is no point of the charts, and yet the person paid for
// its input: the figures of the whole conversation are those of the card and of
// the ledger. A range counts the ones after its first reply.
func TestCacheFiguresCountCompactions(t *testing.T) {
	a := New(Config{})
	turn := func(number int, usage models.Usage) timeline.TurnUsage {
		return timeline.TurnUsage{Number: number, Usage: usage}
	}
	requests := []timeline.TurnUsage{
		turn(1, models.Usage{InputTokens: 1000}),
		turn(0, models.Usage{InputTokens: 1200, CacheReadTokens: 900, CacheWriteTokens: 100}),
		turn(2, models.Usage{InputTokens: 800, CacheReadTokens: 200}),
		turn(0, models.Usage{InputTokens: 900, CacheReadTokens: 700}),
		turn(3, models.Usage{InputTokens: 500, CacheReadTokens: 100}),
	}
	series := a.usage.cacheSeriesOf(requests)
	all := series.within(0)
	if total := timeline.Sum(requests); !series.used || all.tokens.input() != 4400 || all.tokens != tokensOf(total) || all.rate() != timeline.CacheRate(total) {
		t.Errorf("the view splits %d as %+v, the ledger says %+v", all.tokens.input(), all.tokens, total)
	}
	if !series.writes || len(all.replies) != 3 {
		t.Errorf("%d replies, writes shown: %v", len(all.replies), series.writes)
	}
	if last := series.within(2); last.tokens.input() != 2200 || last.tokens[tokenHit] != 1000 {
		t.Errorf("the last 2 replies add up to %d, %+v", last.tokens.input(), last.tokens)
	}
}
