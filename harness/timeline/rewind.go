package timeline

import (
	"math"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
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
	// given is what the model was given beside the conversation after each
	// notice of it, in order.
	given []given
	// rewinds are the times the Session went back, in order.
	rewinds []rewind
	// parent is the message that started the Run before the one a message
	// started, nil for the first, and sent holds the messages of each parent
	// in the order they were sent.
	parent map[*Item]*Item
	sent   map[*Item][]*Item
}

func newBranches() branches {
	return branches{made: map[*Item]uint64{}, parent: map[*Item]*Item{}, sent: map[*Item][]*Item{}}
}

// report is one report of the Agent, at the Event number: what it said, and
// all the Agent had reported by then.
type report struct {
	number   uint64
	at       time.Time
	update   contract.SessionUpdate
	semantic Semantic
}

// reported folds in one report the tool accepted.
func (s *State) reported(u contract.SessionUpdate, at time.Time) {
	s.semantic.update(u)
	r := report{number: s.head, at: at, update: u, semantic: s.semantic}
	s.past.reports = append(s.past.reports, r)
	s.plans.take(r)
}

// reportsAt are the reports of the conversation as it stood at the Event at.
func (b *branches) reportsAt(at uint64) []report {
	return slices.DeleteFunc(slices.Clone(b.reports), func(r report) bool { return !b.holds(r.number, at) })
}

// rewind is one time the Session went back, at the Event number: the Events
// after kept, up to it, were left behind.
type rewind struct{ kept, number uint64 }

// now is the point of the conversation as it stands.
const now = math.MaxUint64

// holds reports whether the Event number is part of the conversation as it
// stood at the Event at. A rewind that was itself left behind says nothing.
func (b *branches) holds(number, at uint64) bool {
	if number > at {
		return false
	}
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

// starts notes a message that started a Run, sent under the conversation
// items: it goes on from the last such message among them.
func (b *branches) starts(message *Item, items []*Item) {
	var parent *Item
	if last := lastStart(items); last >= 0 {
		parent = items[last]
	}
	b.parent[message] = parent
	b.sent[parent] = append(b.sent[parent], message)
}

// lastStart is the index of the last message that started a Run, or -1.
func lastStart(items []*Item) int {
	for i, item := range slices.Backward(items) {
		if item.StartsRun {
			return i
		}
	}
	return -1
}

// sessionRewound shows the conversation as it stood where the Session went
// back to: its Items, and the steps and status the Agent had reported. What
// the Runs left behind used and changed still counts, since it happened.
func (s *State) sessionRewound(e core.SessionRewound) bool {
	s.past.rewinds = append(s.past.rewinds, rewind{kept: e.Kept, number: e.Number})
	s.items, s.semantic, s.plans = s.stoodAt(now)
	s.rules.wentBack(&s.past, s.items)
	return true
}

// stoodAt returns the conversation as it stood at the Event at, and what the
// Agent had reported and planned by then. The title is the one of now.
func (s *State) stoodAt(at uint64) ([]*Item, Semantic, plans) {
	items := slices.DeleteFunc(slices.Clone(s.past.items), func(item *Item) bool { return !s.past.holds(s.past.made[item], at) })
	reports, then := s.past.reportsAt(at), Semantic{}
	if last := len(reports) - 1; last >= 0 {
		then = reports[last].semantic
	}
	semantic := s.semantic
	semantic.Status, semantic.Steps = then.Status, slices.Clone(then.Steps)
	return items, semantic, plansOf(reports)
}

// Versions returns the messages that were sent in one another's place, message
// among them, in the order they were sent. A message that started no Run has
// none. The slice is the State's own.
func (s *State) Versions(message *Item) []*Item {
	parent, ok := s.past.parent[message]
	if !ok {
		return nil
	}
	return s.past.sent[parent]
}

// Branch is the conversation as it last stood with one message in it.
type Branch struct {
	Items    []*Item
	Semantic Semantic
	// EarlierPlans are the plans before the one in Semantic, as the State has
	// them.
	EarlierPlans []Plan
	// Last started the last Run of the Branch: a Prompt goes on with the
	// Branch after it.
	Last models.MessageID
}

// BranchOf returns the conversation as it last stood with the message id in
// it. It reports false when no such message started a Run, and when that is
// the conversation as it stands.
func (s *State) BranchOf(id models.MessageID) (Branch, bool) {
	with := map[*Item]bool{}
	var last *Item
	for _, item := range s.past.items {
		if item.StartsRun && (item.Message == id || with[s.past.parent[item]]) {
			with[item], last = true, item
		}
	}
	if at := lastStart(s.items); last == nil || at >= 0 && s.items[at] == last {
		return Branch{}, false
	}
	end := uint64(now)
	if i := slices.IndexFunc(s.past.rewinds, func(r rewind) bool { return r.number > s.past.made[last] }); i >= 0 {
		end = s.past.rewinds[i].number - 1
	}
	items, semantic, plans := s.stoodAt(end)
	return Branch{Items: items, Semantic: semantic, EarlierPlans: plans.earlier, Last: last.Message}, true
}
