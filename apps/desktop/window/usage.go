package window

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// usage is what the open conversation cost, cached and took, each worked out from
// the ledger once: a card shows the whole of what its view shows a part of. All
// of it is memos, so that a card reads its numbers again only as they change.
type usage struct {
	// now is the clock the cache's end is counted from, conv the open
	// conversation, and catalog the models with their rates. A memo that reads
	// one of the last two follows it.
	now     clock
	conv    func() *conversation
	catalog modelCatalog

	// requests is the ledger, and answered the part of it that a reply ended,
	// which a request on its way does not change.
	requests, answered *ui.Memo[[]timeline.TurnUsage]
	// cost is every request with its price, and costFigures what its card shows.
	cost        *ui.Memo[*costSeries]
	costFigures *ui.Memo[costFigures]
	// cache is every reply with how much of its input it read from the cache.
	// tokens, facts and curve are what its card shows of all of it.
	cache  *ui.Memo[*cacheSeries]
	tokens *ui.Memo[tokenCounts]
	facts  *ui.Memo[cacheFacts]
	curve  *ui.Memo[[]tokenCounts]
	// ends stands apart, so that the countdown, which changes each minute,
	// remakes only itself. tick moves on as it is due to change.
	ends *ui.Memo[cacheEnd]
	tick *ui.Signal[int]
	// speed is every reply with its speed, and speedWhole all of it with its
	// figures. speedCurve is the last points of it, and speedNow the latest one or
	// the live estimate.
	speed      *ui.Memo[*speedSeries]
	speedWhole *ui.Memo[*speedShown]
	speedCurve *ui.Memo[[]speedPoint]
	speedNow   *ui.Memo[speedReading]
}

func newUsage(now clock, conv func() *conversation, catalog modelCatalog) usage {
	return usage{now: now, conv: conv, catalog: catalog}
}

// follow keeps what the open conversation used, so that the cards read it again
// as it changes and not on every Event.
func (u *usage) follow() {
	u.requests = ui.NewMemoFunc(func() []timeline.TurnUsage {
		if cv := u.conv(); cv != nil {
			return cv.state().Requests()
		}
		return nil
	}, slices.Equal[[]timeline.TurnUsage])
	u.answered = ui.NewMemoFunc(func() []timeline.TurnUsage { return answeredOf(u.requests.Get()) }, slices.Equal[[]timeline.TurnUsage])
	u.cost = ui.NewMemo(func() *costSeries { return u.costSeriesOf(u.answered.Get()) })
	u.costFigures = ui.NewMemo(func() costFigures { return u.cost.Get().figures() })
	u.followCache()
	u.followSpeed()
}

// answeredOf is the requests without those at the end that no reply ended for:
// they used nothing yet.
func answeredOf(requests []timeline.TurnUsage) []timeline.TurnUsage {
	n := len(requests)
	for n > 0 && !replied(requests[n-1]) && requests[n-1].Usage == (models.Usage{}) {
		n--
	}
	return requests[:n]
}

func (u *usage) followCache() {
	u.tick = ui.NewSignal(0)
	u.cache = ui.NewMemo(func() *cacheSeries { return u.cacheSeriesOf(u.answered.Get()) })
	whole := ui.NewMemo(func() *cacheShown { return u.cache.Get().within(0) })
	u.tokens = ui.NewMemo(func() tokenCounts { return whole.Get().tokens })
	u.facts = ui.NewMemo(func() cacheFacts { return whole.Get().facts(u.cost.Get().saved) })
	u.curve = ui.NewMemoFunc(func() []tokenCounts { return u.cache.Get().curve() }, slices.Equal[[]tokenCounts])
	u.ends = ui.NewMemo(func() cacheEnd {
		u.tick.Get()
		cv := u.conv()
		if cv == nil || !u.cache.Get().used {
			return cacheEnd{}
		}
		return u.cacheEnds(cacheMoment{u.requests.Get(), cv.state().Compacted(), u.now()})
	})
}

// holds reports whether the card of the given name, the cost, the cache or the
// speed, has something to show. A binding that calls it follows what the card
// reads.
func (u *usage) holds(name string) bool {
	switch name {
	case cardCost:
		return u.costFigures.Get().known
	case cardCache:
		return u.cache.Get().used
	case cardSpeed:
		return u.speedNow.Get().Latest > 0
	}
	return false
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
	ui.Watch(func() due { return due{u.ends.Get().until, u.tick.Get()} }, func(d, _ due) {
		cancel()
		cancel = func() {}
		if d.at.IsZero() {
			return
		}
		cancel = c.After(d.at.Sub(u.now()), func() { u.tick.Set(u.tick.Peek() + 1) })
	})
}
