package window

import (
	"reflect"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// usage is what the cards of the cost, the cache and the speed read of the open
// conversation. Each is a memo, so that a card reads its
// numbers again only as they change, and a nil one says the card has nothing to
// show.
type usage struct {
	// now is the clock the cache's end is counted from, conv the open
	// conversation, and catalog the models with their rates. A memo that reads
	// one of the last two follows it.
	now     clock
	conv    func() *conversation
	catalog modelCatalog

	requests *ui.Memo[[]timeline.TurnUsage]
	cost     *ui.Memo[*costSummary]
	cache    *ui.Memo[*cacheSummary]
	// ends, kinds, facts and curve are the parts of the cache that the card
	// shows apart, so that the countdown, which changes each minute, remakes
	// only itself.
	ends  *ui.Memo[cacheEnd]
	kinds *ui.Memo[[3]cacheKind]
	facts *ui.Memo[cacheFact]
	curve *ui.Memo[[]cacheShares]
	rate  *ui.Memo[float64]
	// speed is every reply of the conversation, which the Speed view shows a
	// window of, and speedWhole all of it, which its card shows. speedCurve is
	// the last points of it, and speedNow the latest one or the live estimate.
	speed      *ui.Memo[*speedSeries]
	speedWhole *ui.Memo[*speedShown]
	speedCurve *ui.Memo[[]speedPoint]
	speedNow   *ui.Memo[speedReading]
	// tick moves on as the countdown of the cache changes its text.
	tick *ui.Signal[int]
}

func newUsage(now clock, conv func() *conversation, catalog modelCatalog) usage {
	return usage{now: now, conv: conv, catalog: catalog}
}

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

// follow keeps what the open conversation cost, so that the cards
// read it again as it changes and not on every Event.
func (u *usage) follow() {
	u.tick = ui.NewSignal(0)
	u.requests = ui.NewMemoFunc(func() []timeline.TurnUsage {
		if cv := u.conv(); cv != nil {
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
}

// cacheNow is what the card of the cache shows at this time: nothing while no
// request used the cache.
func (u *usage) cacheNow() *cacheSummary {
	u.tick.Get()
	cv := u.conv()
	if cv == nil {
		return nil
	}
	facts := cacheFacts{Requests: u.requests.Get(), Compacted: cv.state().Compacted(), Now: u.now()}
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

// holds reports whether the card of the given name, the cost, the cache or the
// speed, has something to show. A binding that calls it follows what the card
// reads.
func (u *usage) holds(name string) bool {
	switch name {
	case cardCost:
		return u.cost.Get() != nil
	case cardCache:
		return u.cache.Get() != nil
	default:
		return u.speedNow.Get().Latest > 0
	}
}

// followCountdown sets one timer for the next change of the cache's countdown,
// and none while the countdown stands still: a request that comes sets it
// again at once, and the timer goes with the card that follows it. A card that
// comes back after that change was due reads the time at once.
func (u *usage) followCountdown() {
	c := ui.Current()
	cancel := func() {}
	ui.OnCleanup(func() { cancel() })
	type due struct {
		at time.Time
		// tick changes with every timer, so that one that came before its time
		// sets the next.
		tick int
	}
	ui.Watch(func() due {
		d := due{tick: u.tick.Get()}
		if sum := u.cache.Get(); sum != nil {
			d.at = sum.Ends.Until
		}
		return d
	}, func(d, _ due) {
		cancel()
		cancel = func() {}
		if d.at.IsZero() {
			return
		}
		cancel = c.After(d.at.Sub(u.now()), func() { u.tick.Set(u.tick.Peek() + 1) })
	})
}
