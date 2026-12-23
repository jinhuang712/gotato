package timeline

import (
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
func (b *replyBook) callOpened(e core.ToolCallOpened) bool {
	r := b.of(e.MessageID)
	if r.done {
		return false
	}
	r.called = true
	b.stream(r)
	r.endThinking(e.Time)
	for _, p := range r.pieces {
		p.item.Streaming = false
		p.item.Phase = r.phaseOf(p.given)
	}
	return true
}

// closeOpen ends the reply in flight, if any: a reply ends at the next
// reply_started, turn_ended or run_ended when no reply_ended came.
func (b *replyBook) closeOpen(at time.Time) {
	if b.open != nil {
		b.end(b.open, at)
	}
}

func (b *replyBook) end(r *reply, at time.Time) {
	r.endThinking(at)
	for _, item := range r.items() {
		item.Streaming = false
	}
	r.streaming = false
	r.done = true
	if b.open == r {
		b.open = nil
	}
}

// reply is one model reply being folded: its thinking Item, a reply Item for
// each stretch of one phase, and the text its kept parts add up to.
type reply struct {
	id            models.MessageID
	thinking      *Item
	pieces        []piece
	started       time.Time
	kept          []said
	keptReasoning string
	thought       bool
	// called says the model began a tool call, so a text with no phase of its
	// own is commentary.
	called    bool
	streaming bool
	done      bool
}

// piece is a reply Item and the phase its provider gave it, if any.
type piece struct {
	item  *Item
	given models.TextPhase
}

// said is a stretch of what a reply says to the person: its text, the phase
// its provider gave it, and what it is.
type said struct {
	text         string
	given, phase models.TextPhase
}

// labelLast gives the last piece the phase its provider named only after its text.
func (r *reply) labelLast(phase models.TextPhase) bool {
	n := len(r.pieces)
	if phase == "" || n == 0 || r.pieces[n-1].given != "" {
		return false
	}
	last := &r.pieces[n-1]
	last.given, last.item.Phase, last.item.Labeled = phase, phase, true
	return true
}

// endThinking ends the reply's thinking as something follows it, and fixes how
// long it thought, once.
func (r *reply) endThinking(at time.Time) {
	if r.thinking == nil {
		return
	}
	r.thinking.Streaming = false
	if r.thought {
		return
	}
	r.thought = true
	if !r.started.IsZero() {
		r.thinking.Elapsed = at.Sub(r.started)
	}
}

// phaseOf is what a text of the reply is as far as it is known now.
func (r *reply) phaseOf(given models.TextPhase) models.TextPhase {
	if given == "" && r.called {
		return models.TextPhaseCommentary
	}
	return given
}

// keep adds a kept part to what the parts before it add up to.
func (r *reply) keep(e core.ReplyPartKept) {
	text := e.Text
	if e.Phase == models.TextPhaseCommentary {
		text = e.Reasoning + text
	} else {
		r.keptReasoning += e.Reasoning
	}
	if text == "" {
		return
	}
	if n := len(r.kept); n == 0 || r.kept[n-1].given != e.Phase {
		r.kept = append(r.kept, said{given: e.Phase})
	}
	r.kept[len(r.kept)-1].text += text
}

// items are the Items of the reply.
func (r *reply) items() []*Item {
	var out []*Item
	if r.thinking != nil {
		out = append(out, r.thinking)
	}
	for _, p := range r.pieces {
		out = append(out, p.item)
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
