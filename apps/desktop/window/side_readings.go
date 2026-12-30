package window

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// readingsAtOnce is how many histories are read at a time for the cards.
const readingsAtOnce = 2

// errCutShort is the error of a history that was not read to its end.
var errCutShort = errors.New("window: the history was not read to its end")

// reading is what a card can say of a whole conversation: how many messages the
// person sent, and how many tokens the last request held. at is when the
// conversation last changed, as the list said when it was read.
type reading struct {
	at                time.Time
	exchanges, tokens int
}

// sideReadings is what the window read of the conversations it does not follow:
// the numbers alone, since the Daemon keeps their histories.
type sideReadings struct {
	// kept holds the last reading of each conversation, by its ID. The map changes
	// in place, so what changes it tells the signal.
	kept *ui.Signal[map[string]reading]
	// slots has a place for each history that is being read.
	slots chan struct{}
}

func newSideReadings() sideReadings {
	return sideReadings{kept: ui.NewSignalFunc(map[string]reading{}, nil), slots: make(chan struct{}, readingsAtOnce)}
}

// readingsOf is how many messages the person sent in a conversation and how many
// tokens its last request held. known is false while the window has not read it
// as it stands, and zero is a number like any other. A binding that calls it
// follows the conversation, and has nothing read: followReadings does.
func (b *sidebar) readingsOf(s contract.SessionInfo) (exchanges, tokens int, known bool) {
	if cv, whole := b.a.convs.following(s.ID); whole {
		r := readingOf(cv.state(), s.UpdatedAt)
		return r.exchanges, r.tokens, true
	}
	r, ok := b.readings.kept.Get()[s.ID]
	if s.Running || !ok || !r.at.Equal(s.UpdatedAt) {
		return 0, 0, false
	}
	return r.exchanges, r.tokens, true
}

// followReadings reads what readingsOf says of a conversation for as long as its
// row is there and enabled reports true: once for each change the list tells of,
// and only while the window does not follow the conversation anyway.
func (b *sidebar) followReadings(id string, enabled func() bool) {
	var reads asking
	ui.OnCleanup(reads.drop)
	ui.Watch(func() unread {
		if !enabled() {
			return unread{}
		}
		return b.unreadOf(id)
	}, func(now, _ unread) {
		reads.drop()
		if !now.due {
			return
		}
		fetch(reads.next(b.a.daemon), func(backend Backend, ctx context.Context) (reading, error) {
			return b.readings.read(ctx, backend, id, now.at)
		}, func(r reading, err error) {
			reads.drop()
			// [LIMITATION] a history that could not be read is not known, and is read again once it changes, its row comes back or the Daemon does.
			if err == nil {
				b.readings.keep(id, r, b.a.convs.sessions.Peek())
			}
		})
	})
}

// unread says whether a history is due to be read, and as of which change.
type unread struct {
	due bool
	at  time.Time
}

// unreadOf reports whether nothing says the numbers of an idle conversation as
// the list has it. The open one and one that runs are followed, or will be as
// soon as they can. A binding that calls it follows all of these.
func (b *sidebar) unreadOf(id string) unread {
	a := b.a
	s, listed := a.convs.session(id)
	if !listed || s.Running || a.convs.selected.Get() == id || a.link.Get() != linkUp {
		return unread{}
	}
	if cv, _ := a.convs.following(id); cv != nil {
		return unread{}
	}
	if r, ok := b.readings.kept.Get()[id]; ok && r.at.Equal(s.UpdatedAt) {
		return unread{}
	}
	// Two Times of one moment are the same to == only in one zone.
	return unread{due: true, at: s.UpdatedAt.UTC()}
}

// following returns a conversation while the window follows its Events, and nil
// otherwise. whole says that its history was read and the connection holds. A
// binding that calls it follows the conversation.
//
// [LIMITATION] a history that was cut short counts as whole from when the connection is back until its rest arrives.
func (c *conversations) following(id string) (cv *conversation, whole bool) {
	c.followed.Get()
	cv = c.byID[id]
	if cv == nil {
		return nil, false
	}
	// feed is no signal, and one of these changes with it.
	cv.state()
	whole = cv.cardReady()
	if cv.feed == nil {
		return nil, false
	}
	return cv, whole
}

// read reads the history of a conversation up to where it stands, off the UI
// thread, and keeps nothing of it but the numbers.
func (r *sideReadings) read(ctx context.Context, backend Backend, id string, at time.Time) (reading, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
	}
	// [LIVENESS] a row that went while it waited opens no stream.
	if err := ctx.Err(); err != nil {
		return reading{}, err
	}
	state, whole := timeline.New(), false
	err := backend.Watch(ctx, id, Watcher{
		Apply:    func(e core.Event) { state.Apply(e) },
		CaughtUp: func() { whole = true; stop() },
		Reset:    func() { state = timeline.New() },
		Link: func(up bool) {
			// [LIVENESS] a Watch waits for a Daemon that is away, and the other rows would wait with it.
			if !up {
				stop()
			}
		},
	})
	if !whole {
		return reading{}, errors.Join(errCutShort, err)
	}
	return readingOf(state, at), nil
}

// readingOf counts what the state of a conversation holds. What another Session,
// a schedule or a tool said is no message of the person, and what a conversation
// that went back left behind is no part of it.
func readingOf(state *timeline.State, at time.Time) reading {
	r := reading{at: at, tokens: state.Context().TotalTokens}
	for _, it := range state.Items() {
		if it.Kind == timeline.ItemUser && it.From == nil {
			r.exchanges++
		}
	}
	return r
}

// keep takes a reading of a conversation in the place of the one before.
func (r *sideReadings) keep(id string, n reading, listed []contract.SessionInfo) {
	kept := r.kept.Peek()
	kept[id] = n
	// [LIVENESS] a window open for weeks holds no more readings than the list has conversations.
	if len(kept) > len(listed) {
		present := make(map[string]bool, len(listed))
		for _, s := range listed {
			present[s.ID] = true
		}
		maps.DeleteFunc(kept, func(id string, _ reading) bool { return !present[id] })
	}
	r.kept.Notify()
}
