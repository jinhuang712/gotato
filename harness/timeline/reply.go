package timeline

import (
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

func (s *State) reasoningDelta(e core.ReasoningDelta) bool {
	r := s.replies.of(e.MessageID)
	if r.done {
		return false
	}
	if e.Phase == models.TextPhaseCommentary {
		return s.say(r, e.Text, e.Phase, e.Time)
	}
	item := s.thinkingItem(r, e.Time)
	item.Text += e.Text
	item.Streaming = true
	s.replies.stream(r)
	return true
}

func (s *State) textDelta(e core.TextDelta) bool {
	r := s.replies.of(e.MessageID)
	if r.done {
		return false
	}
	if e.Text == "" {
		return r.labelLast(e.Phase)
	}
	return s.say(r, e.Text, e.Phase, e.Time)
}

// say adds a delta of what the reply says to the person: to its last piece,
// or to a new one when the provider gives it another phase.
func (s *State) say(r *reply, text string, given models.TextPhase, at time.Time) bool {
	r.endThinking(at)
	if n := len(r.pieces); n == 0 || r.pieces[n-1].given != given {
		s.addPiece(r, given, at)
	}
	item := r.pieces[len(r.pieces)-1].item
	item.Text += text
	item.Streaming = true
	s.replies.stream(r)
	return true
}

// replyPartKept takes the text the kept parts add up to when it is longer than
// what the Items hold, which restores a reply after a reattach.
func (s *State) replyPartKept(e core.ReplyPartKept) bool {
	r := s.replies.of(e.MessageID)
	if r.done {
		return false
	}
	r.keep(e)
	s.replies.stream(r)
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
			r.endThinking(e.Time)
			p.item.Text, p.item.Streaming, changed = k.text, i == len(r.kept)-1, true
		}
	}
	return changed
}

// finishReply sets a reply's final text and reasoning from its Message, and
// makes an Item for each of its tool calls.
func (s *State) finishReply(m models.Message, model string, cutOff bool, at time.Time) {
	r := s.replies.of(m.ID)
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
	// A reply that was cut off names no model.
	if model != "" {
		for _, item := range r.items() {
			item.Model = model
		}
	}
	s.replies.end(r, at)
	for _, c := range m.ToolCalls {
		s.toolCalled(c, at)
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
		s.rules.byModel(item)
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
	s.rules.byModel(item)
	r.pieces = append(r.pieces, piece{item: item, given: given})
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
