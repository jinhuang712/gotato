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

// seenWith is the results looked at once the person looks at the conversation
// open, or at none: those kept that are of a Session of the list and still
// count, and the one of open when its card says something new.
func (p Prefs) seenWith(list []contract.SessionInfo, open string, now time.Time) map[string]time.Time {
	seen := map[string]time.Time{}
	for _, s := range list {
		if at, ok := p.Seen[s.ID]; ok && now.Sub(at) < newFor {
			seen[s.ID] = at
		}
		if state := stateOf(s, p, now); s.ID == open && (state == cardDone || state == cardFailed) {
			seen[s.ID] = s.Last.EndedAt
		}
	}
	return seen
}

// untilOld is how long until the next result that is new stops being so by its
// age. It is false when none is new.
func (p Prefs) untilOld(list []contract.SessionInfo, now time.Time) (time.Duration, bool) {
	wait, ok := time.Duration(0), false
	for _, s := range list {
		if state := stateOf(s, p, now); state != cardDone && state != cardFailed {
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
	p := a.prefs.Peek()
	if p.SeenSince.IsZero() {
		p.SeenSince = a.cfg.Now()
		a.prefs.keep(p)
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
		p := a.prefs.Peek()
		seen := p.seenWith(v.list, v.open, a.cfg.Now())
		if maps.EqualFunc(seen, p.Seen, time.Time.Equal) {
			return
		}
		p.Seen = seen
		a.prefs.keep(p)
	}, nil)
}
