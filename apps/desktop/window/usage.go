package window

import (
	"reflect"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// usage is what the cards of the cost, cache, speed and what the conversation used
// read of the open conversation. Each is a memo, so that a card reads its
// numbers again only as they change, and a nil one says the card has nothing to
// show.
type usage struct {
	// a is the App whose open conversation is counted.
	a        *App
	requests *ui.Memo[[]timeline.TurnUsage]
	// replies is requests with the output of a reply whose Turn has not ended,
	// which the speed is measured from.
	replies *ui.Memo[[]timeline.TurnUsage]
	cost    *ui.Memo[*costSummary]
	cache   *ui.Memo[*cacheSummary]
	speed   *ui.Memo[*speedSummary]
	// ends, kinds, facts and curve are the parts of the cache that the card
	// shows apart, so that the countdown, which changes each minute, remakes
	// only itself.
	ends  *ui.Memo[cacheEnd]
	kinds *ui.Memo[[3]cacheKind]
	facts *ui.Memo[cacheFact]
	curve *ui.Memo[[]cacheShares]
	rate  *ui.Memo[float64]
	// speedCurve follows completed replies independently of the live estimate.
	speedCurve *ui.Memo[[]speedPoint]
	// extensions and sources are what the conversation used.
	extensions, sources *ui.Memo[*usedCard]
	// tick moves on as the countdown of the cache changes its text.
	tick *ui.Signal[int]
}

func newUsage(a *App) usage { return usage{a: a} }

// cacheFact is what the large card of the cache says besides the kinds of
// input: how many Turns missed, why the last one did, and what the cache saved.
type cacheFact struct {
	Misses     int
	Why, Saved string
}

// samePtr reports whether two values that are made anew are the same by what
// they hold.
func samePtr[T any](x, y *T) bool {
	return x == y || (x != nil && y != nil && reflect.DeepEqual(*x, *y))
}

// sameLedger reports whether two ledgers hold the same skills and sources, which the cards of what the conversation used show.
func sameLedger(x, y timeline.Ledger) bool {
	return slices.Equal(x.Skills, y.Skills) && slices.Equal(x.Sources, y.Sources)
}

// followUsage keeps what the open conversation cost and used, so that the cards
// read it again as it changes and not on every Event.
func (u *usage) follow() {
	u.tick = ui.NewSignal(0)
	u.requests = ui.NewMemoFunc(func() []timeline.TurnUsage {
		if cv := u.a.conv(); cv != nil {
			return cv.state().Requests()
		}
		return nil
	}, slices.Equal[[]timeline.TurnUsage])
	u.cost = ui.NewMemoFunc(func() *costSummary {
		if sum, ok := u.costOf(u.requests.Get()); ok {
			return &sum
		}
		return nil
	}, samePtr[costSummary])
	u.cache = ui.NewMemoFunc(u.cacheNow, samePtr[cacheSummary])
	u.followCache()
	u.followSpeed()
	ledger := ui.NewMemoFunc(func() timeline.Ledger {
		if cv := u.a.conv(); cv != nil {
			return cv.state().Ledger()
		}
		return timeline.Ledger{}
	}, sameLedger)
	u.extensions = usedMemo(ledger, usedExtensions)
	u.sources = usedMemo(ledger, usedSources)
}

// cacheNow is what the card of the cache shows at this time: nothing while no
// request used the cache.
func (u *usage) cacheNow() *cacheSummary {
	u.tick.Get()
	cv := u.a.conv()
	if cv == nil {
		return nil
	}
	facts := cacheFacts{Requests: u.requests.Get(), Compacted: cv.state().Compacted(), Now: u.a.cfg.Now()}
	if sum, ok := u.cacheOf(facts); ok {
		return &sum
	}
	return nil
}

// cachePart follows a part of the cache, the zero value while there is none.
func cachePart[T comparable](cache *ui.Memo[*cacheSummary], part func(*cacheSummary) T) *ui.Memo[T] {
	return ui.NewMemo(func() T {
		var zero T
		if sum := cache.Get(); sum != nil {
			return part(sum)
		}
		return zero
	})
}

// followCache follows the parts of the cache that the card shows apart.
func (u *usage) followCache() {
	u.ends = cachePart(u.cache, func(c *cacheSummary) cacheEnd { return c.Ends })
	u.kinds = cachePart(u.cache, func(c *cacheSummary) [3]cacheKind { return c.Kinds })
	u.facts = cachePart(u.cache, func(c *cacheSummary) cacheFact { return cacheFact{c.Misses, c.Why, c.Saved} })
	u.rate = cachePart(u.cache, func(c *cacheSummary) float64 { return c.Rate })
	u.curve = ui.NewMemoFunc(func() []cacheShares {
		if sum := u.cache.Get(); sum != nil {
			return sum.Curve
		}
		return nil
	}, slices.Equal[[]cacheShares])
}

// usedMemo follows one of the cards of what the conversation used: nil while it
// holds nothing.
func usedMemo(ledger *ui.Memo[timeline.Ledger], of func(timeline.Ledger) usedCard) *ui.Memo[*usedCard] {
	return ui.NewMemoFunc(func() *usedCard {
		if card := of(ledger.Get()); card.Total > 0 {
			return &card
		}
		return nil
	}, samePtr[usedCard])
}

// holds reports whether the card of the given name has something to show. A
// binding that calls it follows what the card reads.
func (u *usage) holds(name string) bool {
	switch name {
	case cardCost:
		return u.cost.Get() != nil
	case cardCache:
		return u.cache.Get() != nil
	case cardSpeed:
		return u.speed.Get() != nil
	default:
		return u.listed(name).Get() != nil
	}
}

// listed is what the conversation used, of the card of the given name.
func (u *usage) listed(name string) *ui.Memo[*usedCard] {
	if name == cardExtensions {
		return u.extensions
	}
	return u.sources
}

// followCountdown sets one timer for the next change of the cache's countdown,
// and none while the countdown stands still: a request that comes sets it
// again at once, and the timer goes with the card that follows it.
func (u *usage) followCountdown() {
	c := ui.Current()
	cancel := func() {}
	ui.OnCleanup(func() { cancel() })
	ui.Watch(func() time.Time {
		sum := u.cache.Get()
		if sum == nil || sum.Ends.Next == 0 {
			return time.Time{}
		}
		return u.a.cfg.Now().Add(sum.Ends.Next)
	}, func(at, _ time.Time) {
		cancel()
		cancel = func() {}
		if at.IsZero() {
			return
		}
		cancel = c.After(at.Sub(u.a.cfg.Now()), func() { u.tick.Set(u.tick.Peek() + 1) })
	})
}
