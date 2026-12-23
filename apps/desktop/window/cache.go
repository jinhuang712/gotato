package window

import (
	"fmt"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// curveTurns is how many Turns the curve of the cache shows.
const curveTurns = 24

// nearEnd is how long before the cache ends the card says it is near. It is
// 10 minutes and not 5, since the harness compacts a large idle conversation 5
// minutes before its cache ends, and a warning at 5 minutes would never show.
const nearEnd = 10 * time.Minute

// The reasons a Turn read less from the cache than it could. A reason that is
// not known is "", and the card does not say it.
const (
	whyModel   = "Model changed"
	whyCompact = "Compacted"
	whyIdle    = "Idle too long"
	whySetup   = "Setup changed"
)

// cacheKind is one kind of input token over the conversation.
type cacheKind struct {
	Name   string
	Tokens uint64
	// Share is the part of the input, between 0 and 1.
	Share float64
}

// cacheShares is how one Turn's input split, each part between 0 and 1.
type cacheShares struct {
	Read, Write, Fresh float64
}

// The kinds of input, by their index in what cacheKinds gives.
const (
	kindRead = iota
	kindWrite
	kindFresh
)

// savedNothing is what the cache saved while what was written has not been read.
const savedNothing = "Nothing yet"

// endsCompacted is what the Cache card says of a cache a compaction ended.
const endsCompacted = "Compacted"

// cacheEnd says when the cache the last request left ends.
type cacheEnd struct {
	// Known is false when no request used tokens, or the provider's time to
	// keep the cache is not known.
	Known bool
	// Text is the countdown at the time asked for, "Expired" once the time ran
	// out, and "Compacted" when a compaction ended the cache.
	Text string
	// Near says the cache ends in 10 minutes or less and has not ended.
	Near bool
	// Until is when Text changes; zero when it does not change again.
	Until time.Time
}

// cacheSummary is what the Cache card shows.
type cacheSummary struct {
	// Rate is the share of all input read from the cache, between 0 and 1.
	Rate float64
	// Kinds are cache read, cache write and not cached, in this order.
	Kinds [3]cacheKind
	// Curve is the split of the input of the last Turns, oldest first.
	Curve []cacheShares
	// Misses counts the Turns that read less from the cache than they could,
	// and Why says why the last one did, or "" when there was none or the reason
	// is not known.
	Misses int
	Why    string
	// Saved is what the cache saved, or "" while the cost is not known.
	Saved string
	Ends  cacheEnd
}

// cacheFacts are what the Cache card is made from.
type cacheFacts struct {
	Requests []timeline.TurnUsage
	// Compacted says a compaction ended since the last Turn started.
	Compacted bool
	Now       time.Time
}

// cacheOf turns the requests of a conversation into what the Cache card shows
// at a time. It reports false while no request read from or wrote to the
// cache, as a provider that reports no cache has nothing to show.
func (u *usage) cacheOf(f cacheFacts) (cacheSummary, bool) {
	requests := f.Requests
	total := timeline.Sum(requests)
	if total.CacheReadTokens+total.CacheWriteTokens == 0 {
		return cacheSummary{}, false
	}
	turns := usedTurns(requests)
	out := cacheSummary{
		Rate:  timeline.CacheRate(total),
		Kinds: cacheKinds(total),
		Curve: cacheCurve(requests, turns),
		Saved: u.savedText(requests),
		Ends:  u.cacheEnds(f),
	}
	missed := misses(requests, turns)
	out.Misses = len(missed)
	if len(missed) > 0 {
		out.Why = u.whyMissed(requests, missed[len(missed)-1])
	}
	return out, true
}

// usedTurns are the indexes of the Turns that used input, in order. The request
// of a compaction is not one.
func usedTurns(requests []timeline.TurnUsage) []int {
	var used []int
	for i, t := range requests {
		if t.Number != 0 && t.Usage.InputTokens > 0 {
			used = append(used, i)
		}
	}
	return used
}

// cacheKinds splits the input into what was read from the cache, written to it
// and sent fresh.
func cacheKinds(u models.Usage) [3]cacheKind {
	fresh := uint64(0)
	if cached := u.CacheReadTokens + u.CacheWriteTokens; u.InputTokens > cached {
		fresh = u.InputTokens - cached
	}
	kinds := [3]cacheKind{{Name: kindNames[kindRead], Tokens: u.CacheReadTokens}, {Name: kindNames[kindWrite], Tokens: u.CacheWriteTokens}, {Name: kindNames[kindFresh], Tokens: fresh}}
	for i := range kinds {
		kinds[i].Share = shareOf(kinds[i].Tokens, u.InputTokens)
	}
	return kinds
}

// shareOf is part over whole, or 0 when there is no whole.
func shareOf(part, whole uint64) float64 {
	if whole == 0 {
		return 0
	}
	return float64(part) / float64(whole)
}

// cacheCurve is the split of the input of the last Turns of turns, oldest
// first.
func cacheCurve(requests []timeline.TurnUsage, turns []int) []cacheShares {
	var curve []cacheShares
	for _, i := range turns[max(len(turns)-curveTurns, 0):] {
		kinds := cacheKinds(requests[i].Usage)
		curve = append(curve, cacheShares{kinds[0].Share, kinds[1].Share, kinds[2].Share})
	}
	return curve
}

// misses are the indexes of the Turns that read less from the cache than they
// could. A Turn could read what the Turn before it cached, read and written,
// as far as its own input goes; it missed when it read less than half of that.
// The first Turn, and one that follows a Turn that cached nothing, never miss.
// A conversation taken back to an earlier message sends a shorter request and
// reads most of it, so it misses none.
func misses(requests []timeline.TurnUsage, turns []int) []int {
	var missed []int
	for n := 1; n < len(turns); n++ {
		before, turn := requests[turns[n-1]].Usage, requests[turns[n]].Usage
		cached := before.CacheReadTokens + before.CacheWriteTokens
		if cached > 0 && float64(turn.CacheReadTokens) < float64(min(cached, turn.InputTokens))*half {
			missed = append(missed, turns[n])
		}
	}
	return missed
}

// whyMissed says why the Turn at index i read less from the cache than it
// could, from the first of these that holds: the model changed, a compaction
// came between, the Turn came after the provider let the cache go, or the
// instruction and the definitions of the Tools differ; "" when none holds.
func (u *usage) whyMissed(requests []timeline.TurnUsage, i int) string {
	turn := requests[i]
	before, compacted, ok := turnBefore(requests, i)
	switch {
	case !ok:
		return ""
	case before.Model != "" && turn.Model != "" && before.Model != turn.Model:
		return whyModel
	case compacted:
		return whyCompact
	case u.letGo(before, turn):
		return whyIdle
	case before.Request != nil && turn.Request != nil && before.Request.Setup != turn.Request.Setup:
		return whySetup
	}
	return ""
}

// turnBefore is the Turn before the one at index i, if there is one, and
// whether a compaction came between the two. The requests of compactions stand
// before the Turn they were made for.
func turnBefore(requests []timeline.TurnUsage, i int) (before timeline.TurnUsage, compacted, ok bool) {
	compacted = requests[i].Compacted
	for _, r := range slices.Backward(requests[:i]) {
		if r.Number != 0 {
			return r, compacted, true
		}
		compacted = compacted || compacts(r)
	}
	return timeline.TurnUsage{}, compacted, false
}

// letGo reports whether turn came later after before than its provider keeps
// the cache. It did not when the time or the provider's limit is not known.
func (u *usage) letGo(before, turn timeline.TurnUsage) bool {
	minutes := u.cacheMinutes(turn.Model)
	if minutes <= 0 || before.StartedAt.IsZero() || turn.StartedAt.IsZero() {
		return false
	}
	return turn.StartedAt.Sub(before.StartedAt) > time.Duration(minutes)*time.Minute
}

// compacts reports whether a row of the ledger says that a compaction ended: as
// a mark on the Turn after it, or as the compaction's own request. One that
// failed left the conversation, and with it the cache, as they were.
func compacts(t timeline.TurnUsage) bool { return t.Compacted || (t.Number == 0 && !t.Failed) }

// anyModel takes the first model that names a reply's.
func anyModel(contract.ModelInfo) bool { return true }

// cacheMinutes is how long the provider of the model a reply names keeps the
// prompt cache. Zero is not known.
func (u *usage) cacheMinutes(model string) int {
	m, _ := u.catalog.named(model, anyModel)
	return m.CacheMinutes
}

// savedText says what the cache saved on the conversation, or nothing while
// its cost is not known. Until what was written is read, the cache costs more
// than it saves.
func (u *usage) savedText(requests []timeline.TurnUsage) string {
	if _, known := u.spent(requests); !known {
		return ""
	}
	saved := 0.0
	for _, t := range requests {
		if rates, ok := u.ratesOf(t.Model); ok {
			saved += timeline.Saved(t.Usage, rates)
		}
	}
	if saved <= 0 {
		return savedNothing
	}
	return money(saved)
}

// cacheEnds says when the cache ends: the provider's time to keep it after the
// last request that reached the provider started. A Turn's request counts as
// soon as its reply ended, which names its model, though its usage comes with
// the end of the Turn, tools included; the request of a compaction counts by
// its usage. A compaction since that request ended the cache, as the next
// request sends another prompt, and the card says "Compacted" and not
// "Expired", which is for the time that ran out. A compaction that failed counts
// for neither, since the next request sends the prompt of the last Turn.
func (u *usage) cacheEnds(f cacheFacts) cacheEnd {
	requests := f.Requests
	at := lastSent(requests)
	if at < 0 {
		return cacheEnd{}
	}
	last := requests[at]
	if f.Compacted || last.Number == 0 || slices.ContainsFunc(requests[at+1:], func(t timeline.TurnUsage) bool { return t.Compacted }) {
		return cacheEnd{Known: true, Text: endsCompacted}
	}
	minutes := u.cacheMinutes(last.Model)
	if minutes <= 0 || last.StartedAt.IsZero() {
		return cacheEnd{}
	}
	over := last.StartedAt.Add(time.Duration(minutes) * time.Minute)
	left := over.Sub(f.Now)
	text, next := countdown(left)
	end := cacheEnd{Known: true, Text: text, Near: left > 0 && left <= nearEnd}
	if next > 0 {
		end.Until = over.Add(next - left)
	}
	return end
}

// lastSent is the index of the last request that reached the provider, without
// those of compactions that failed, or -1.
func lastSent(requests []timeline.TurnUsage) int {
	for i, t := range slices.Backward(requests) {
		if !t.Failed && (t.Usage != (models.Usage{}) || (t.Number != 0 && t.Model != "")) {
			return i
		}
	}
	return -1
}

// countdown writes the time left, in minutes rounded up: 42m, 1h, 1h 05m;
// <1m in the last minute, and Expired once it is over. It also says how long
// until the text changes, which is 0 once it is Expired.
func countdown(left time.Duration) (text string, next time.Duration) {
	switch {
	case left <= 0:
		return "Expired", 0
	case left <= time.Minute:
		return "<1m", left
	}
	minutes := int((left + time.Minute - 1) / time.Minute)
	return minutesText(minutes), left - time.Duration(minutes-1)*time.Minute
}

// minutesText writes minutes as 42m, 1h or 1h 05m.
func minutesText(minutes int) string {
	switch {
	case minutes < timeBase:
		return fmt.Sprintf("%dm", minutes)
	case minutes%timeBase == 0:
		return fmt.Sprintf("%dh", minutes/timeBase)
	}
	return fmt.Sprintf("%dh %02dm", minutes/timeBase, minutes%timeBase)
}
