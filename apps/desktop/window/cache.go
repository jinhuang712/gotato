package window

import (
	"fmt"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// curveTurns is how many Turns the curve of the cache shows.
const curveTurns = 24

// nearEnd is how long before the cache ends the card says it is near. It is
// 10 minutes and not 5, since the harness compacts a large idle conversation 5
// minutes before its cache ends, and a warning at 5 minutes would never show.
const nearEnd = 10 * time.Minute

// missWhy is why a Turn read less from the cache than it could.
type missWhy int

// The reasons of a miss.
const (
	whyUnknown missWhy = iota
	whyModel
	whyCompact
	whyIdle
	whySetup
	missWhys
)

// missWords say the reasons of a miss.
var missWords = [missWhys]string{"Cause unknown", "Model changed", "Compacted", "Idle too long", "Setup changed"}

// cacheState is where the cache that the last request left stands.
type cacheState int

// The states of the cache. It is not known when no request used tokens, or while
// the provider's time to keep it is not.
const (
	cacheNotKnown cacheState = iota
	cacheLasts
	cacheExpired
	cacheCompacted
)

// cacheEnd says when the cache the last request left ends.
type cacheEnd struct {
	state cacheState
	// minutes are those left, rounded up, while the cache lasts.
	minutes int
	// until is when the minutes change; zero when they do not change again.
	until time.Time
}

// near reports whether the cache lasts and ends in nearEnd or less.
func (e cacheEnd) near() bool {
	return e.state == cacheLasts && time.Duration(e.minutes)*time.Minute <= nearEnd
}

// words say the end on a card: 42m, 1h, 1h 05m and <1m in the last minute, or
// what ended the cache.
func (e cacheEnd) words() string {
	switch {
	case e.state == cacheNotKnown:
		return ""
	case e.state == cacheExpired:
		return "Expired"
	case e.state == cacheCompacted:
		return "Compacted"
	case e.minutes == 1:
		return "<1m"
	case e.minutes < timeBase:
		return fmt.Sprintf("%dm", e.minutes)
	case e.minutes%timeBase == 0:
		return fmt.Sprintf("%dh", e.minutes/timeBase)
	}
	return fmt.Sprintf("%dh %02dm", e.minutes/timeBase, e.minutes%timeBase)
}

// cacheFacts are what the large card of the cache says besides the kinds of
// input: how many Turns missed, why the last one did, and what the cache saved.
type cacheFacts struct {
	misses int
	why    missWhy
	saved  saving
}

// facts are those of the range, whose requests saved so much.
func (s *cacheShown) facts(saved saving) cacheFacts {
	facts := cacheFacts{misses: len(s.missed), saved: saved}
	if facts.misses > 0 {
		facts.why = s.missed[facts.misses-1].why
	}
	return facts
}

// usedTurns are the indexes of the Turns that used input, in order. The request
// of a compaction is not one.
func usedTurns(requests []timeline.TurnUsage) []int {
	var used []int
	for i, t := range requests {
		if !t.IsCompaction() && t.Usage.InputTokens > 0 {
			used = append(used, i)
		}
	}
	return used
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
// instruction and the definitions of the Tools differ.
func (u *usage) whyMissed(requests []timeline.TurnUsage, i int) missWhy {
	turn := requests[i]
	before, compacted, ok := turnBefore(requests, i)
	switch {
	case !ok:
		return whyUnknown
	case differ(before.Asked, turn.Asked), differ(before.Model, turn.Model):
		return whyModel
	case compacted:
		return whyCompact
	case u.letGo(before, turn):
		return whyIdle
	case before.Request != nil && turn.Request != nil && before.Request.Setup != turn.Request.Setup:
		return whySetup
	}
	return whyUnknown
}

// differ reports whether two models are known and are not one.
func differ(x, y string) bool { return x != "" && y != "" && x != y }

// turnBefore is the Turn before the one at index i, if there is one, and
// whether a compaction came between the two. The requests of compactions stand
// before the Turn they were made for.
func turnBefore(requests []timeline.TurnUsage, i int) (before timeline.TurnUsage, compacted, ok bool) {
	compacted = requests[i].Compacted
	for _, r := range slices.Backward(requests[:i]) {
		if !r.IsCompaction() {
			return r, compacted, true
		}
		compacted = compacted || compacts(r)
	}
	return timeline.TurnUsage{}, compacted, false
}

// letGo reports whether turn came later after before than its provider keeps
// the cache. It did not when the time or the provider's limit is not known.
func (u *usage) letGo(before, turn timeline.TurnUsage) bool {
	minutes := u.cacheMinutes(turn)
	if minutes <= 0 || before.StartedAt.IsZero() || turn.StartedAt.IsZero() {
		return false
	}
	return turn.StartedAt.Sub(before.StartedAt) > time.Duration(minutes)*time.Minute
}

// compacts reports whether a row of the ledger says that a compaction ended: as
// a mark on the Turn after it, or as the compaction's own request. One that
// failed left the conversation, and with it the cache, as they were.
func compacts(t timeline.TurnUsage) bool { return t.Compacted || (t.IsCompaction() && !t.Failed) }

// cacheMinutes is how long the provider of the model that a request was sent to
// keeps the prompt cache. Zero is not known.
func (u *usage) cacheMinutes(t timeline.TurnUsage) int {
	m, _ := u.catalog.info(t.ModelID())
	return m.CacheMinutes
}

// cacheMoment is what the end of the cache depends on: the requests so far,
// whether a compaction ended since the last Turn started, and the time.
type cacheMoment struct {
	requests  []timeline.TurnUsage
	compacted bool
	now       time.Time
}

// cacheEnds says when the cache ends: the provider's time to keep it after the
// last request that reached the provider started. A request counts by its
// usage, and that of a Turn by the model its reply named too, since a provider
// may report no usage. A compaction since that request ended the cache, as the next
// request sends another prompt. A compaction that failed counts for neither,
// since the next request sends the prompt of the last Turn.
func (u *usage) cacheEnds(m cacheMoment) cacheEnd {
	at := lastSent(m.requests)
	if at < 0 {
		return cacheEnd{}
	}
	last := m.requests[at]
	if m.compacted || last.IsCompaction() || slices.ContainsFunc(m.requests[at+1:], func(t timeline.TurnUsage) bool { return t.Compacted }) {
		return cacheEnd{state: cacheCompacted}
	}
	minutes := u.cacheMinutes(last)
	if minutes <= 0 || last.StartedAt.IsZero() {
		return cacheEnd{}
	}
	over := last.StartedAt.Add(time.Duration(minutes) * time.Minute)
	left := over.Sub(m.now)
	if left <= 0 {
		return cacheEnd{state: cacheExpired}
	}
	kept, next := countdown(left)
	return cacheEnd{state: cacheLasts, minutes: kept, until: over.Add(next - left)}
}

// lastSent is the index of the last request that reached the provider, without
// those of compactions that failed, or -1.
func lastSent(requests []timeline.TurnUsage) int {
	for i, t := range slices.Backward(requests) {
		if !t.Failed && (t.Usage != (models.Usage{}) || (!t.IsCompaction() && t.Model != "")) {
			return i
		}
	}
	return -1
}

// countdown is the time left in minutes, rounded up, and how long until there is
// one less.
func countdown(left time.Duration) (minutes int, next time.Duration) {
	minutes = int((left + time.Minute - 1) / time.Minute)
	return minutes, left - time.Duration(minutes-1)*time.Minute
}
