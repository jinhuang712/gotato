package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// markAt is a place in the stream where a mark can move: the line of an item in
// the live work of row, or the header of that work when item is empty. The zero
// markAt is nowhere.
type markAt struct {
	row, item string
	// rolled tells the one line of brief work from the same call in the fold.
	rolled bool
}

// moves reports whether the mark at a place is the one that moves. A binding
// that calls it follows the live work.
func (v *streamView) moves(at markAt) bool { return at != markAt{} && v.moving.Get() == at }

// movingMark is where the one moving mark of the stream is: at the last call
// that runs of those that show, or else at a thought being written, or else at
// the header while it says no more than Working. A row that leaves still shows its
// header and its items while the next one is live, so a place names its row too.
func (a *App) movingMark(v *streamView) markAt {
	rows := v.index.Get().rows
	live := slices.IndexFunc(rows, func(r streamRow) bool { return r.live })
	if live < 0 {
		return markAt{}
	}
	key, work := rows[live].key(), rows[live].work
	rolls, runs := a.rolls(v.cv, key), toolRuns
	if rolls {
		shown := newestRecapped(work)
		runs = func(it *timeline.Item) bool { return it.ID == shown && toolRuns(it) }
	}
	at := lastFunc(work, runs)
	if at < 0 && !rolls {
		at = lastFunc(work, thinks)
	}
	switch {
	case at >= 0:
		return markAt{row: key, item: work[at].ID, rolled: rolls}
	case v.cv.doing() == wordWorking:
		return markAt{row: key}
	}
	return markAt{}
}

// thinks reports whether an item is a thought still being written.
func thinks(it *timeline.Item) bool { return it.Kind == timeline.ItemThinking && it.Streaming }

// movingSquares builds a mark that shows only while it is the one that moves.
func movingSquares(v *streamView, at markAt, m *markMotion) {
	ui.Show(func() bool { return v.moves(at) }, func() {
		ui.Box().Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Center)).Draw(m.draw)
	})
}
