package timeline

import (
	"math"
	"slices"

	"github.com/jinhuang712/gotato/core"
)

// branches holds what a State needs when its Session goes back to an earlier
// message: all that was ever shown, and where the Session went back.
type branches struct {
	// items are every Item in order, those left behind too, and made the
	// number of the stored Event each came with or after.
	items []*Item
	made  map[*Item]uint64
	// reports are the Agent's reports as they were after each, in order.
	reports []report
	// rewinds are the times the Session went back, in order.
	rewinds []rewind
}

// report is what the Agent had reported at the Event number.
type report struct {
	number   uint64
	semantic Semantic
}

// rewind is one time the Session went back, at the Event number: the Events
// after kept, up to it, were left behind.
type rewind struct{ kept, number uint64 }

// holds reports whether the Event number is part of the conversation as it
// stands. A rewind that was itself left behind says nothing.
func (b *branches) holds(number uint64) bool {
	at := uint64(math.MaxUint64)
	for _, r := range slices.Backward(b.rewinds) {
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

// sessionRewound shows the conversation as it stood where the Session went
// back to: its Items, and the steps and status the Agent had reported. What
// the Runs left behind used and changed still counts, since it happened.
func (s *State) sessionRewound(e core.SessionRewound) bool {
	s.past.rewinds = append(s.past.rewinds, rewind{kept: e.Kept, number: e.Number})
	s.items = slices.DeleteFunc(slices.Clone(s.past.items), func(item *Item) bool { return !s.past.holds(s.past.made[item]) })
	then := Semantic{}
	for _, r := range s.past.reports {
		if s.past.holds(r.number) {
			then = r.semantic
		}
	}
	s.semantic.Status, s.semantic.Steps = then.Status, then.Steps
	return true
}
