package window

import (
	"maps"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// newFor is how long a result the person did not look at is new. An older one
// counts as looked at.
const newFor = week

// looked reports whether the result of a Session's Run that ended at the time
// given counts as looked at: the person saw it, it is older than newFor, or it
// ended before the window kept track.
func (p Prefs) looked(id string, ended, now time.Time) bool {
	return p.SeenSince.IsZero() || !ended.After(p.SeenSince) || now.Sub(ended) >= newFor || p.Seen[id].Equal(ended)
}

// hasNews says that a card's state is a result the person did not look at.
func hasNews(state cardState) bool { return state == cardDone || state == cardFailed }

// seenChange is what changes of the results looked at: those to forget and those
// to keep, by their Session.
type seenChange struct{ stale, fresh map[string]time.Time }

// lookedAt is the change once the person looks at the conversation open, or at
// none. The result of open is kept when its card says something new. One kept that
// is of no Session of the list, or no longer counts by its age, is forgotten.
func (p Prefs) lookedAt(list []contract.SessionInfo, open string, now time.Time) seenChange {
	c := seenChange{stale: maps.Clone(p.Seen), fresh: map[string]time.Time{}}
	for _, s := range list {
		if now.Sub(p.Seen[s.ID]) < newFor {
			delete(c.stale, s.ID)
		}
		if s.ID == open && hasNews(stateOf(s, p, now)) {
			c.fresh[s.ID] = s.Last.EndedAt
		}
	}
	return c
}

// none says that nothing changes.
func (c seenChange) none() bool { return len(c.stale)+len(c.fresh) == 0 }

// apply makes the change in p. A result that another window has looked at since
// is not stale.
func (c seenChange) apply(p *Prefs) {
	maps.DeleteFunc(p.Seen, func(id string, at time.Time) bool {
		stale, ok := c.stale[id]
		return ok && at.Equal(stale)
	})
	for id, at := range c.fresh {
		put(&p.Seen, id, at)
	}
}

// untilOld is how long until the next result that is new stops being so by its
// age. It is false when none is new.
func (p Prefs) untilOld(list []contract.SessionInfo, now time.Time) (time.Duration, bool) {
	wait, ok := time.Duration(0), false
	for _, s := range list {
		if !hasNews(stateOf(s, p, now)) {
			continue
		}
		if left := s.Last.EndedAt.Add(newFor).Sub(now); !ok || left < wait {
			wait, ok = left, true
		}
	}
	return wait, ok
}

// trackSeen starts to keep track of the results the person looks at, the first
// time the window runs.
func (a *App) trackSeen() {
	if a.prefs.Peek().SeenSince.IsZero() {
		now := a.now()
		a.prefs.change(func(p *Prefs) { p.SeenSince = now })
	}
}

// followSeen keeps the result of the open conversation as looked at while the
// conversation shows in the window the person works in, and forgets the results
// that no longer matter. Behind another app nobody looks at it.
func (a *App) followSeen() {
	active := ui.Current().WindowActive()
	type view struct {
		list []contract.SessionInfo
		open string
	}
	ui.WatchFunc(func() view {
		v := view{list: a.convs.sessions.Get()}
		if active.Get() && a.panes.shown() == paneBody {
			v.open = a.convs.selected.Get()
		}
		return v
	}, func(v, _ view) {
		// [DATA-LOSS] a list that has not arrived yet forgets nothing.
		if v.list == nil {
			return
		}
		if seen := a.prefs.Peek().lookedAt(v.list, v.open, a.now()); !seen.none() {
			a.prefs.change(seen.apply)
		}
	}, nil)
}
