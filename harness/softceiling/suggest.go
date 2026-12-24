package softceiling

import (
	"cmp"
	"math"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models/catalog"
)

const (
	// LeastTokens is the smallest size tried, and a suggestion is a multiple of
	// roundTokens. Sizes are tried gridTokens apart.
	LeastTokens = 50_000
	roundTokens = 50_000
	gridTokens  = 10_000
	// surePart is how far off the size may be, as a part of it, for a
	// suggestion: around it the cost changes slowly.
	surePart = 0.25
	// leastSaving is the smallest saving worth a suggestion: less is inside
	// what the replay may be off by.
	leastSaving = 0.05
)

// How the runtime compacts, as far as a replay needs it: the tail a
// compaction keeps whole, how long before the cache expires an idle one runs,
// and when it runs with a short cache.
//
// [WORKAROUND] the runtime exports none of these numbers; the tests compare the tail and the merge with what it does. They go when it answers for them.
const (
	tailTokens     = 20_000
	idleLead       = 5 * time.Minute
	idleOtherwise  = 55 * time.Minute
	shortRetention = 5 * time.Minute
	// keptShare is how much of what it closes a Segment keeps: 4% to 7% in 4
	// compactions of work with tools, with claude-haiku-5-5.
	keptShare = 0.05
	// The Segments merge past one part in mergeDivisor of the room a soft
	// ceiling leaves beside the tail and what is read again, between leastMerge
	// and mostMerge, down to mergeTo of that. A small ceiling keeps a shorter
	// tail and leaves less to read again: a quarter and a third of it at most.
	mergeDivisor, leastMerge, mostMerge, mergeTo = 8, 4_000, 50_000, 0.5
	tailDivisor, rereadTokens, rereadDivisor     = 4, 32_000, 3
	// recapTokens is what the model writes for a Recap, its reasoning with it.
	recapTokens = 2_000
)

// mergePast is the size past which the Segments merge, at a soft ceiling of
// size, which is LeastTokens or more.
func mergePast(size float64) float64 {
	room := size - min(tailTokens, size/tailDivisor) - min(rereadTokens, size/rereadDivisor)
	return min(max(room/mergeDivisor, leastMerge), mostMerge)
}

// Model is what a replay needs of a model.
type Model struct {
	// ID is the model as the Histories name it.
	ID    string
	Rates contract.Rates
	// Retention is how long the provider keeps the prompt cache. Zero is 5
	// minutes.
	Retention time.Duration
	// CeilingTokens is the size past which a conversation is compacted at
	// once, and SoftCeilingTokens the default past which it is when a Run
	// ends, 0 for none.
	CeilingTokens, SoftCeilingTokens int
}

// Suggest is the soft ceiling that best balances what the person's work on the
// model would have cost against how often it would have been compacted, rounded
// up. It is nil when that size is not known to within surePart, when it is the
// one in force, and when it would save too little, or might save nothing.
func Suggest(histories []History, again Reread, m Model) *contract.SuggestedCeiling {
	if !again.sure() || m.CeilingTokens < LeastTokens {
		return nil
	}
	w := workOn(histories, m)
	low, high := max(0, again.mean-again.half), again.mean+again.half
	size, known := w.sizeFor(low, again.mean, high)
	if !known || size == w.inForce() || size > float64(m.CeilingTokens) {
		return nil
	}
	suggested, current := w.play(size, again.mean), w.play(w.inForce(), again.mean)
	costLess := less(suggested.dollars, current.dollars)
	savesAt := func(reread float64) bool {
		return w.play(size, reread).dollars < w.play(w.inForce(), reread).dollars
	}
	// With no compaction at the size in force, how many more there would be is no share of anything.
	if current.compactions == 0 || costLess < leastSaving || !savesAt(low) || !savesAt(high) {
		return nil
	}
	return &contract.SuggestedCeiling{
		Tokens: int(size), CostLess: costLess,
		TimeMore:        -less(w.requests(suggested, again.mean), w.requests(current, again.mean)),
		CompactionsMore: -less(float64(suggested.compactions), float64(current.compactions)),
	}
}

// work is the person's work on one model, as rows of requests that go on from
// one another, with the mean of what a request adds and gets.
type work struct {
	model Model
	// front is the largest front of a request on the model.
	front float64
	rows  [][]played
	// count is how many requests the rows hold, and meanStep and meanOut the
	// means of their step and out.
	count             int
	meanStep, meanOut float64
}

// sizeFor is the size that balances the work when mean is read again after a
// compaction, rounded up. It is known only when the sizes for low and high lie
// close enough to it.
func (w work) sizeFor(low, mean, high float64) (size float64, known bool) {
	if len(w.rows) == 0 {
		return 0, false
	}
	size = w.balance(mean)
	atLow, atHigh := w.balance(low), w.balance(high)
	if math.IsInf(max(size, atLow, atHigh), 1) || math.Abs(atHigh-atLow)/2 > surePart*size {
		return 0, false
	}
	return math.Ceil(size/roundTokens) * roundTokens, true
}

// less is how much less one amount is than another, as a share of the other.
func less(one, other float64) float64 { return 1 - one/other }

// played is one request of the replay: what it adds to the Context, in tokens,
// and what it gets.
type played struct {
	gap       time.Duration
	step, out float64
	startsRun bool
}

// workOn is the work of the Histories on a model. What was read again after a
// real compaction is no work, and is left out: the replay adds its own.
func workOn(histories []History, m Model) work {
	w := work{model: m}
	if w.model.Retention <= 0 {
		w.model.Retention = shortRetention
	}
	for _, h := range histories {
		w.front = max(w.front, h.frontOn(m.ID))
	}
	for _, h := range histories {
		w.rows = append(w.rows, w.rowsOf(h)...)
	}
	step, out := 0.0, 0.0
	for _, row := range w.rows {
		for _, r := range row {
			step, out = step+r.step, out+r.out
			w.count++
		}
	}
	count := float64(max(w.count, 1))
	w.meanStep, w.meanOut = max(1, step/count), out/count
	return w
}

// frontOn is the largest front of the requests that ran on the model.
func (h History) frontOn(model string) float64 {
	front := 0.0
	for _, r := range h.requests {
		if r.model == model {
			front = max(front, r.front)
		}
	}
	return front
}

// rowsOf are the rows of one Session's requests that ran on the model.
func (w work) rowsOf(h History) [][]played {
	var rows [][]played
	var before request
	since := stretch + 1
	for _, r := range h.requests {
		since++
		if r.afterCompaction {
			since = 0
		}
		if r.model == w.model.ID {
			if !r.goesOnFrom(before) {
				rows = append(rows, nil)
			}
			row := &rows[len(rows)-1]
			*row = append(*row, played{gap: r.gap, step: w.stepOf(r, before, since), out: r.out, startsRun: r.startsRun})
		}
		before = r
	}
	return rows
}

// goesOnFrom says the request goes on from the one before it, on one model.
func (r request) goesOnFrom(before request) bool { return !r.startsAnew && r.model == before.model }

// stepOf is what a request added to the Context, since requests after a
// compaction.
func (w work) stepOf(r, before request, since int) float64 {
	switch {
	case !r.goesOnFrom(before):
		// A row starts with all its request holds, written anew.
		return max(0, r.prompt-w.front)
	case r.afterCompaction:
		// What the request added is not known apart from what the compaction took away.
		return 0
	case since <= stretch:
		return max(0, r.prompt-before.prompt-before.again)
	}
	return max(0, r.prompt-before.prompt)
}

// inForce is the size in force: the soft ceiling, or the ceiling with none.
func (w work) inForce() float64 {
	if soft := w.model.SoftCeilingTokens; soft > 0 && soft <= w.model.CeilingTokens {
		return float64(soft)
	}
	return float64(w.model.CeilingTokens)
}

// balance is the size, in tokens, between the cheapest one and the one in
// force, that gets the most of what the cheapest would save for the least of
// the compactions it would add, each as a share. What a compaction costs in time
// and in quality is not known, and it is the same for each of them, so the
// shares need neither. It is infinite when no size holds what a compaction
// leaves.
func (w work) balance(reread float64) float64 {
	sizes := w.curve(reread)
	cheapest := point{size: math.Inf(1), dollars: math.Inf(1)}
	for _, p := range sizes {
		if p.dollars < cheapest.dollars {
			cheapest = p
		}
	}
	current := w.play(w.inForce(), reread)
	saved, added := current.dollars-cheapest.dollars, cheapest.compactions-float64(current.compactions)
	if cheapest.size >= w.inForce() || saved <= 0 || added <= 0 {
		// Nothing is weighed: the cheapest size adds no compactions, or there is nothing to save.
		return cheapest.size
	}
	best, most := cheapest.size, math.Inf(-1)
	for _, p := range sizes {
		score := (current.dollars-p.dollars)/saved - (p.compactions-float64(current.compactions))/added
		if p.size >= cheapest.size && p.size <= w.inForce() && score > most {
			best, most = p.size, score
		}
	}
	return best
}

// point is what the work comes to at one size.
type point struct{ size, dollars, compactions float64 }

// curve plays the work at every size that holds what a compaction leaves. Each
// is read with its two neighbors, since the replay jumps a little from one to
// the next.
func (w work) curve(reread float64) []point {
	var raw []point
	for size := float64(LeastTokens); size <= float64(w.model.CeilingTokens); size += gridTokens {
		// [IMPORTANT] at a size that what a compaction leaves may pass by itself, every Run would compact again, for nothing.
		if w.front+mergePast(size)+tailTokens+reread >= size {
			continue
		}
		b := w.play(size, reread)
		raw = append(raw, point{size, b.dollars, float64(b.compactions)})
	}
	smooth := make([]point, len(raw))
	for i, p := range raw {
		near := raw[max(i-1, 0):min(i+2, len(raw))]
		smooth[i].size = p.size
		for _, n := range near {
			smooth[i].dollars += n.dollars / float64(len(near))
			smooth[i].compactions += n.compactions / float64(len(near))
		}
	}
	return smooth
}

// requests is how many requests a bill stands for: those of the work, and those
// that read again after each compaction. A request takes about as long at every
// size, so they stand for the time.
func (w work) requests(b bill, reread float64) float64 {
	return float64(w.count) + float64(b.compactions)*reread/w.meanStep
}

// bill is what a replay of the work came to.
type bill struct {
	dollars     float64
	compactions int
}

// play plays the work with a soft ceiling of size, when a compaction makes
// the model read reread tokens again.
// [LIMITATION] a Session is taken to stay in memory while it idles; one whose Daemon ended was not compacted, at any size.
func (w work) play(size, reread float64) bill {
	var total bill
	for _, row := range w.rows {
		b := w.playRow(row, size, reread)
		total.dollars, total.compactions = total.dollars+b.dollars, total.compactions+b.compactions
	}
	return total
}

// playRow plays one row of the work.
func (w work) playRow(row []played, size, reread float64) bill {
	var b bill
	held, segments := w.front, 0.0
	for i, r := range row {
		written := 0.0
		switch fresh := held - w.front - segments; {
		case w.due(r, size, held, fresh):
			b.dollars += w.recap(held)
			segments = closed(segments+(fresh-tailTokens)*keptShare, size)
			written = segments + tailTokens + reread
			held = w.front + written
			b.compactions++
			b.dollars += w.catchUp(held-reread/2, reread)
		case i > 0 && r.gap > w.model.Retention:
			written = held
		}
		rates := ratesAt(w.model.Rates, held+r.step)
		b.dollars += ((held-written)*rates.CacheRead + (written+r.step)*rates.CacheWrite + r.out*rates.Output) / perMillion
		held += r.step
	}
	return b
}

// recap is what a compaction costs in a Context of held tokens: the model reads
// it from the cache and writes the Recap.
func (w work) recap(held float64) float64 {
	rates := ratesAt(w.model.Rates, held)
	return (held*rates.CacheRead + recapTokens*rates.Output) / perMillion
}

// closed is what the Segments hold after a compaction that brought them to
// segments tokens, merged when that is past their budget at a soft ceiling of
// size.
func closed(segments, size float64) float64 {
	if budget := mergePast(size); segments > budget {
		return budget * mergeTo
	}
	return segments
}

// due says a compaction runs before the request, in a Context of held tokens
// of which no Segment holds the fresh ones.
func (w work) due(r played, size, held, fresh float64) bool {
	// The runtime closes nothing of a stretch within the tail. That is also the least an idle Session compacts for.
	if fresh <= tailTokens {
		return false
	}
	idleAfter := idleOtherwise
	if w.model.Retention >= 2*idleLead {
		idleAfter = w.model.Retention - idleLead
	}
	idle := r.gap > idleAfter
	return held > float64(w.model.CeilingTokens) || r.startsRun && (held > size || idle)
}

// catchUp is what the requests cost that read reread tokens again: each reads
// the Context and writes a reply, and adds as much as a request of the work
// does.
func (w work) catchUp(held, reread float64) float64 {
	rates := ratesAt(w.model.Rates, held)
	return reread / w.meanStep * (held*rates.CacheRead + w.meanOut*rates.Output) / perMillion
}

// perMillion is the count of tokens Rates are priced per.
const perMillion = 1e6

// ratesAt is the rates of a request of prompt tokens. A provider that states no
// price for a cache sells what it reads and writes there as input.
func ratesAt(rates contract.Rates, prompt float64) catalog.Prices {
	out := timeline.CatalogRates(rates).At(uint64(prompt))
	out.CacheRead, out.CacheWrite = cmp.Or(out.CacheRead, out.Input), cmp.Or(out.CacheWrite, out.Input)
	return out
}
