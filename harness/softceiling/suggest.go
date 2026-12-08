package softceiling

import (
	"math"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	// LeastTokens is the smallest size tried, and a suggestion is a multiple of
	// roundTokens. Sizes are tried gridTokens apart.
	LeastTokens = 50_000
	roundTokens = 50_000
	gridTokens  = 10_000
	// surePart is how far off the best size may be, as a part of it, for a
	// suggestion: the cost is flat around the best size, so one this far off
	// still costs about the least.
	surePart = 0.25
	// leastSaving is the smallest saving worth a suggestion: less is inside
	// what the replay may be off by.
	leastSaving = 0.05
)

// How the runtime compacts, as far as a replay needs it: the tail a
// compaction keeps whole, the smallest stretch an idle one closes, how long
// before the cache expires it runs, and when it runs with a short cache.
const (
	tailTokens     = 20_000
	idleMinTokens  = 20_000
	idleLead       = 5 * time.Minute
	idleOtherwise  = 55 * time.Minute
	shortRetention = 5 * time.Minute
	// keptShare is how much of what it closes a Segment keeps. Between 5% and
	// 20% it moves the cost by a few points.
	keptShare = 0.13
	// The Segments merge past half the soft ceiling, down to a quarter.
	mergePast, mergeTo = 0.5, 0.25
)

// Model is what a replay needs of a model.
type Model struct {
	// ID is the model as the Histories name it.
	ID    string
	Rates contract.Rates
	// Retention is how long the provider keeps the prompt cache. Zero is 5
	// minutes.
	Retention time.Duration
	// CeilingTokens is the size past which a conversation is compacted at
	// once, and SoftCeilingTokens the one in force when a Run ends, 0 for
	// none.
	CeilingTokens, SoftCeilingTokens int
}

// Suggest is the soft ceiling at which the person's work on the model would
// have cost least, rounded up, since one set too low costs more than one set
// too high. It is nil when that size is not known to within surePart, when it
// is the one in force, and when it would save too little, or might save
// nothing.
func Suggest(histories []History, again Reread, m Model) *contract.SuggestedCeiling {
	if !again.sure() || m.CeilingTokens < LeastTokens {
		return nil
	}
	w := workOn(histories, m)
	if len(w.rows) == 0 {
		return nil
	}
	low, high := max(0, again.mean-again.half), again.mean+again.half
	best, least, most := w.best(again.mean), w.best(low), w.best(high)
	if math.IsInf(most, 1) || (most-least)/2 > surePart*best {
		return nil
	}
	now := m.SoftCeilingTokens
	if now <= 0 || now > m.CeilingTokens {
		now = m.CeilingTokens
	}
	size := int(math.Ceil(best/roundTokens)) * roundTokens
	if size == now || size > m.CeilingTokens {
		return nil
	}
	saves := func(reread float64) float64 {
		return 1 - w.play(float64(size), reread).dollars/w.play(float64(now), reread).dollars
	}
	if saves(again.mean) < leastSaving || saves(low) <= 0 || saves(high) <= 0 {
		return nil
	}
	return &contract.SuggestedCeiling{
		Tokens: size, Saves: saves(again.mean),
		Compactions:    w.play(float64(size), again.mean).compactions,
		CompactionsNow: w.play(float64(now), again.mean).compactions,
	}
}

// work is the person's work on one model, as rows of requests that go on from
// one another, with the mean of what a request adds and gets.
type work struct {
	model     Model
	front     float64
	rows      [][]played
	step, out float64
}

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
		w.front = max(w.front, float64(h.frontTokens))
	}
	for _, h := range histories {
		w.add(h)
	}
	count := 0
	for _, row := range w.rows {
		for _, r := range row {
			w.step, w.out = w.step+r.step, w.out+r.out
			count++
		}
	}
	w.step, w.out = max(1, w.step/float64(max(count, 1))), w.out/float64(max(count, 1))
	return w
}

// add adds the requests of one Session that ran on the model.
func (w *work) add(h History) {
	var before request
	since := stretch + 1
	for _, r := range h.requests {
		since++
		if r.afterCompaction {
			since = 0
		}
		if r.model == w.model.ID {
			if !r.goesOnFrom(before) {
				w.rows = append(w.rows, nil)
			}
			row := &w.rows[len(w.rows)-1]
			*row = append(*row, played{gap: r.gap, step: w.stepOf(r, before, since), out: r.out, startsRun: r.startsRun})
		}
		before = r
	}
}

// goesOnFrom says the request goes on from the one before it, on one model.
func (r request) goesOnFrom(before request) bool { return !r.apart && r.model == before.model }

// stepOf is what a request added to the Context, since requests after a
// compaction.
func (w *work) stepOf(r, before request, since int) float64 {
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

// best is the size, in tokens, at which the work costs least when a
// compaction makes the model read reread tokens again. Each size is read with
// its two neighbors, since the replay jumps a little from one to the next. It
// is infinite when no size holds what a compaction leaves.
func (w work) best(reread float64) float64 {
	var sizes, dollars []float64
	for size := float64(LeastTokens); size <= float64(w.model.CeilingTokens); size += gridTokens {
		// [IMPORTANT] at a size that what a compaction leaves may pass by itself, every Run would compact again, for nothing.
		if w.front+size*mergePast+tailTokens+reread >= size {
			continue
		}
		sizes, dollars = append(sizes, size), append(dollars, w.play(size, reread).dollars)
	}
	best, least := math.Inf(1), math.Inf(1)
	for i, size := range sizes {
		if near := meanOf(dollars[max(i-1, 0):min(i+2, len(dollars))]); near < least {
			best, least = size, near
		}
	}
	return best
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
	var b bill
	for _, row := range w.rows {
		w.playRow(row, size, reread, &b)
	}
	return b
}

// playRow adds one row of the work to the bill.
func (w work) playRow(row []played, size, reread float64, b *bill) {
	held, segments := w.front, 0.0
	for i, r := range row {
		written := 0.0
		switch fresh := held - w.front - segments; {
		case w.due(r, size, held, fresh):
			segments += (fresh - tailTokens) * keptShare
			if segments > size*mergePast {
				segments = size * mergeTo
			}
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
}

// due says a compaction runs before the request, in a Context of held tokens
// of which no Segment holds the fresh ones.
func (w work) due(r played, size, held, fresh float64) bool {
	if fresh <= tailTokens {
		return false
	}
	idleAfter := idleOtherwise
	if w.model.Retention >= 2*idleLead {
		idleAfter = w.model.Retention - idleLead
	}
	idle := r.gap > idleAfter && fresh > idleMinTokens
	return held > float64(w.model.CeilingTokens) || r.startsRun && (held > size || idle)
}

// catchUp is what the requests cost that read reread tokens again: each reads
// the Context and writes a reply, and adds as much as a request of the work
// does.
func (w work) catchUp(held, reread float64) float64 {
	rates := ratesAt(w.model.Rates, held)
	return reread / w.step * (held*rates.CacheRead + w.out*rates.Output) / perMillion
}

// perMillion is the count of tokens Rates are priced per.
const perMillion = 1e6

// ratesAt is the rates of a request of prompt tokens. A provider that states no
// price for a cache sells what it reads and writes there as input.
func ratesAt(rates contract.Rates, prompt float64) contract.Rates {
	above := 0
	out := rates
	for _, t := range rates.Tiers {
		if prompt > float64(t.AboveTokens) && t.AboveTokens >= above {
			above = t.AboveTokens
			out = contract.Rates{Input: t.Input, CacheRead: t.CacheRead, CacheWrite: t.CacheWrite, Output: t.Output}
		}
	}
	if out.CacheRead == 0 {
		out.CacheRead = out.Input
	}
	if out.CacheWrite == 0 {
		out.CacheWrite = out.Input
	}
	return out
}
