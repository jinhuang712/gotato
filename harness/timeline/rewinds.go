package timeline

import (
	"math"
	"slices"

	"github.com/jinhuang712/gotato/core"
)

// Rewinds are the times a Session went back to an earlier Event, in order. They
// say which of its Events are part of the conversation. The zero value is of a
// Session that never went back.
type Rewinds struct{ went []rewind }

// rewind is one time the Session went back, at the Event number: the Events
// after kept, up to it, were left behind.
type rewind struct{ kept, number uint64 }

// now is the point of the conversation as it stands.
const now = math.MaxUint64

// Add takes the next time the Session went back.
func (w *Rewinds) Add(e core.SessionRewound) {
	w.went = append(w.went, rewind{kept: e.Kept, number: e.Number})
}

// Hold reports whether the Event number is part of the conversation as it
// stands.
func (w *Rewinds) Hold(number uint64) bool { return w.holds(number, now) }

// holds reports whether the Event number is part of the conversation as it
// stood at the Event at. A rewind that was itself left behind says nothing.
func (w *Rewinds) holds(number, at uint64) bool {
	if number > at {
		return false
	}
	for _, r := range slices.Backward(w.went) {
		switch {
		case r.number > at:
			continue
		case number > r.number:
			return true
		case number > r.kept:
			return false
		}
		at = r.kept
	}
	return true
}

// before is the last point of the conversation before the first rewind that
// follows the Event number, which is now when none does.
func (w *Rewinds) before(number uint64) uint64 {
	if i := slices.IndexFunc(w.went, func(r rewind) bool { return r.number > number }); i >= 0 {
		return w.went[i].number - 1
	}
	return now
}
