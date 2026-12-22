package timeline

import (
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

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

func (s *State) replyFor(id models.MessageID) *reply {
	r := s.replies[id]
	if r == nil {
		r = &reply{id: id}
		s.replies[id] = r
	}
	return r
}

func (s *State) replyStarted(e core.ReplyStarted) bool {
	s.closeOpen(e.Time)
	r := s.replyFor(e.MessageID)
	r.started = e.Time
	s.open = r
	return false
}

func (s *State) reasoningDelta(e core.ReasoningDelta) bool {
	r := s.replyFor(e.MessageID)
	if r.done {
		return false
	}
	if e.Phase == models.TextPhaseCommentary {
		return s.say(r, e.Text, e.Phase, e.Time)
	}
	item := s.thinkingItem(r, e.Time)
	item.Text += e.Text
	item.Streaming = true
	r.streaming = true
	s.open = r
	return true
}

func (s *State) textDelta(e core.TextDelta) bool {
	r := s.replyFor(e.MessageID)
	if r.done {
		return false
	}
	if e.Text == "" {
		return r.name(e.Phase)
	}
	return s.say(r, e.Text, e.Phase, e.Time)
}

// say adds a delta of what the reply says to the person: to its last piece,
// or to a new one when the provider gives it another phase.
func (s *State) say(r *reply, text string, given models.TextPhase, at time.Time) bool {
	s.endThinking(r, at)
	if n := len(r.pieces); n == 0 || r.pieces[n-1].given != given {
		s.addPiece(r, given, at)
	}
	item := r.pieces[len(r.pieces)-1].item
	item.Text += text
	item.Streaming = true
	r.streaming = true
	s.open = r
	return true
}

// name gives the last piece the phase its provider named only after its text.
func (r *reply) name(phase models.TextPhase) bool {
	n := len(r.pieces)
	if phase == "" || n == 0 || r.pieces[n-1].given != "" {
		return false
	}
	last := &r.pieces[n-1]
	last.given, last.item.Phase, last.item.Labeled = phase, phase, true
	return true
}

// toolCallOpened ends the thinking and the text before the call the model
// begins to write, and says what that text was.
func (s *State) toolCallOpened(e core.ToolCallOpened) bool {
	r := s.replyFor(e.MessageID)
	if r.done {
		return false
	}
	r.called, r.streaming = true, true
	s.open = r
	s.endThinking(r, e.Time)
	for _, p := range r.pieces {
		p.item.Streaming = false
		p.item.Phase = r.phaseOf(p.given)
	}
	return true
}

// phaseOf is what a text of the reply is as far as it is known now.
func (r *reply) phaseOf(given models.TextPhase) models.TextPhase {
	if given == "" && r.called {
		return models.TextPhaseCommentary
	}
	return given
}

// replyPartKept takes the text the kept parts add up to when it is longer than
// what the Items hold, which restores a reply after a reattach.
func (s *State) replyPartKept(e core.ReplyPartKept) bool {
	r := s.replyFor(e.MessageID)
	if r.done {
		return false
	}
	r.keep(e)
	r.streaming = true
	s.open = r
	changed := false
	if r.keptReasoning != "" && (r.thinking == nil || len(r.keptReasoning) > len(r.thinking.Text)) {
		item := s.thinkingItem(r, e.Time)
		item.Text, item.Streaming, changed = r.keptReasoning, true, true
	}
	for i, k := range r.kept {
		if i == len(r.pieces) {
			s.addPiece(r, k.given, e.Time)
		}
		p := r.pieces[i]
		if p.given == k.given && len(k.text) > len(p.item.Text) {
			s.endThinking(r, e.Time)
			p.item.Text, p.item.Streaming, changed = k.text, i == len(r.kept)-1, true
		}
	}
	return changed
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

// finishReply sets a reply's final text and reasoning from its Message, and
// makes an Item for each of its tool calls.
func (s *State) finishReply(m models.Message, model string, cutOff bool, at time.Time) bool {
	r := s.replyFor(m.ID)
	if reasoning := thinkingOf(m); reasoning != "" || r.thinking != nil {
		item := s.thinkingItem(r, at)
		item.Text = reasoning
	}
	told := saidIn(m)
	for len(r.pieces) < len(told) {
		s.addPiece(r, told[len(r.pieces)].given, at)
	}
	for i, p := range r.pieces {
		var final said
		if i < len(told) {
			final = told[i]
		}
		p.item.Text, p.item.Phase, p.item.Labeled, p.item.CutOff = final.text, final.phase, final.given != "", cutOff
	}
	for _, item := range r.items() {
		if model != "" {
			item.Model = model
		}
	}
	s.endReply(r, at)
	for _, c := range m.ToolCalls {
		s.toolCalled(c, at)
	}
	return true
}

// thinkingOf is the reasoning of m that the model wrote for itself.
func thinkingOf(m models.Message) string {
	var b strings.Builder
	for _, p := range m.Parts {
		if p.Kind == models.ContentKindReasoning && p.Phase != models.TextPhaseCommentary {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

// saidIn is what m says to the person, one stretch for each phase its provider
// gave in a row: its text, and the notes a provider keeps with the reasoning,
// each a paragraph of its own.
func saidIn(m models.Message) []said {
	var out []said
	for _, p := range m.Parts {
		note := p.Kind == models.ContentKindReasoning && p.Phase == models.TextPhaseCommentary
		if p.Text == "" || (p.Kind != models.ContentKindText && !note) {
			continue
		}
		n := len(out)
		switch {
		case n == 0 || out[n-1].given != p.Phase:
			out = append(out, said{text: p.Text, given: p.Phase, phase: m.PhaseOf(p)})
		case note:
			out[n-1].text += "\n\n" + p.Text
		default:
			out[n-1].text += p.Text
		}
	}
	return out
}

// closeOpen ends the reply in flight, if any: a reply ends at the next
// reply_started, turn_ended or run_ended when no reply_ended came.
func (s *State) closeOpen(at time.Time) {
	if s.open != nil {
		s.endReply(s.open, at)
	}
}

func (s *State) endReply(r *reply, at time.Time) {
	s.endThinking(r, at)
	for _, item := range r.items() {
		item.Streaming = false
	}
	r.streaming = false
	r.done = true
	if s.open == r {
		s.open = nil
	}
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

// endThinking ends the reply's thinking as something follows it, and fixes how
// long it thought, once.
func (s *State) endThinking(r *reply, at time.Time) {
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

// thinkingItem returns the reply's thinking Item, made before its first piece.
func (s *State) thinkingItem(r *reply, at time.Time) *Item {
	if r.thinking == nil {
		var first *Item
		if len(r.pieces) > 0 {
			first = r.pieces[0].item
		}
		item := &Item{Kind: ItemThinking, At: r.at(at)}
		r.thinking = s.insertBefore(item, "thinking:"+string(r.id), first)
		s.byModel(item)
	}
	return r.thinking
}

// addPiece starts the next piece of what the reply says to the person, which
// ends the one before it.
func (s *State) addPiece(r *reply, given models.TextPhase, at time.Time) {
	if n := len(r.pieces); n > 0 {
		r.pieces[n-1].item.Streaming = false
	}
	item := s.add(&Item{Kind: ItemReply, At: r.at(at), Phase: r.phaseOf(given), Labeled: given != ""}, "reply:"+string(r.id))
	s.byModel(item)
	r.pieces = append(r.pieces, piece{item: item, given: given})
}

// at returns the time of the reply's reply_started, or fallback when none
// came, so a replay without the deltas stamps its Items the same.
func (r *reply) at(fallback time.Time) time.Time {
	if r.started.IsZero() {
		return fallback
	}
	return r.started
}
