package timeline

import (
	"cmp"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// replyBook follows the replies of the model.
type replyBook struct {
	byID map[models.MessageID]*reply
	// open is the reply in flight, or nil.
	open *reply
}

func newReplyBook() replyBook { return replyBook{byID: map[models.MessageID]*reply{}} }

// of returns the reply with an ID, made when an Event names it first.
func (b *replyBook) of(id models.MessageID) *reply {
	r := b.byID[id]
	if r == nil {
		r = &reply{id: id}
		b.byID[id] = r
	}
	return r
}

func (b *replyBook) start(e core.ReplyStarted) {
	b.closeOpen(e.Time)
	r := b.of(e.MessageID)
	r.started = e.Time
	b.open = r
}

// stream notes that r is the reply in flight and its output still arrives.
func (b *replyBook) stream(r *reply) {
	r.streaming = true
	b.open = r
}

func (b *replyBook) streaming() bool { return b.open != nil && b.open.streaming }

// callOpened ends the thinking and the text before the call the model
// begins to write, and says what that text was.
func (b *replyBook) callOpened(e core.ToolCallOpened) {
	r := b.of(e.MessageID)
	if r.done {
		return
	}
	r.callMade()
	b.stream(r)
	for _, st := range r.steps {
		st.end(e.Time)
	}
}

// closeOpen ends the reply in flight, if any: a reply ends at the next
// reply_started, turn_ended or run_ended when no reply_ended came.
func (b *replyBook) closeOpen(at time.Time) {
	if b.open != nil {
		b.end(b.open, at)
	}
}

func (b *replyBook) end(r *reply, at time.Time) {
	for _, st := range r.steps {
		st.end(at)
	}
	r.streaming = false
	r.done = true
	if b.open == r {
		b.open = nil
	}
}

// reply is one model reply being folded: what the model wrote before its first
// tool call and after each, as one step a call.
type reply struct {
	id      models.MessageID
	started time.Time
	// steps are those the reply wrote anything in, in their order.
	steps []*step
	// called says the model began a tool call, so a text with no phase of its
	// own is commentary.
	called    bool
	streaming bool
	done      bool
}

// step returns the step after that many calls, made when it is named first.
func (r *reply) step(calls int) *step {
	i, ok := slices.BinarySearchFunc(r.steps, calls, func(st *step, calls int) int { return cmp.Compare(st.calls, calls) })
	if !ok {
		r.steps = slices.Insert(r.steps, i, &step{calls: calls})
	}
	return r.steps[i]
}

// writing returns the step after that many calls as the model writes it: the
// steps before it ended.
func (r *reply) writing(calls int, at time.Time) *step {
	st := r.step(calls)
	for _, before := range r.steps {
		if before.calls < calls {
			before.end(at)
		}
	}
	return st
}

// stepsOf makes a step for each place between the calls of m that holds a Part.
func (r *reply) stepsOf(m models.Message) {
	for _, p := range m.Parts {
		r.step(p.AfterCalls)
	}
}

// callMade notes that the model began a call, which says what the texts before it
// are.
func (r *reply) callMade() {
	r.called = true
	for _, st := range r.steps {
		for _, p := range st.pieces {
			p.item.Phase = r.phaseOf(p.given)
		}
	}
}

// after is the first Item of what the reply wrote once its model had made more
// than calls calls, or nil.
func (r *reply) after(calls int) *Item {
	for _, st := range r.steps {
		if items := st.items(); st.calls > calls && len(items) > 0 {
			return items[0]
		}
	}
	return nil
}

// phaseOf is what a text of the reply is as far as it is known now.
func (r *reply) phaseOf(given models.TextPhase) models.TextPhase {
	if given == "" && r.called {
		return models.TextPhaseCommentary
	}
	return given
}

// items are the Items of the reply.
func (r *reply) items() []*Item {
	var out []*Item
	for _, st := range r.steps {
		out = append(out, st.items()...)
	}
	return out
}

// at returns the time of the reply's reply_started, or fallback when none
// came, so a replay without the deltas stamps its Items the same.
func (r *reply) at(fallback time.Time) time.Time {
	if r.started.IsZero() {
		return fallback
	}
	return r.started
}
