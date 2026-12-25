package timeline

import (
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

func (s *State) reasoningDelta(e core.ReasoningDelta) {
	r := s.replies.of(e.MessageID)
	if r.done {
		return
	}
	if e.Phase == models.TextPhaseCommentary {
		s.say(r, stretch{given: e.Phase, calls: e.AfterCalls}, e.Text, e.Time)
		return
	}
	item := s.thinkingItem(r, e.Time)
	item.Text += e.Text
	item.Streaming = true
	s.replies.stream(r)
}

func (s *State) textDelta(e core.TextDelta) {
	r, in := s.replies.of(e.MessageID), stretch{given: e.Phase, calls: e.AfterCalls}
	switch {
	case r.done:
	case e.Text == "":
		r.labelLast(in)
	default:
		s.say(r, in, e.Text, e.Time)
	}
}

// say adds a delta of what the reply says to the person: to its last piece, or
// to a new one when another stretch begins.
func (s *State) say(r *reply, in stretch, text string, at time.Time) {
	r.endThinking(at)
	s.replies.stream(r)
	if n := len(r.pieces); n == 0 || r.pieces[n-1].stretch != in {
		if blank(text) {
			return
		}
		s.addPiece(r, in, at)
	}
	item := r.pieces[len(r.pieces)-1].item
	item.Text += text
	item.Streaming = true
}

// replyPartKept takes the text the kept parts add up to when it is longer than
// what the Items hold, which restores a reply after a reattach.
func (s *State) replyPartKept(e core.ReplyPartKept) {
	r := s.replies.of(e.MessageID)
	if r.done {
		return
	}
	r.keep(e)
	s.replies.stream(r)
	if r.keptReasoning != "" && (r.thinking == nil || len(r.keptReasoning) > len(r.thinking.Text)) {
		item := s.thinkingItem(r, e.Time)
		item.Text, item.Streaming = r.keptReasoning, true
	}
	for i, k := range r.kept {
		if i == len(r.pieces) {
			s.addPiece(r, k.stretch, e.Time)
		}
		p := r.pieces[i]
		if p.stretch == k.stretch && len(k.text) > len(p.item.Text) {
			r.endThinking(e.Time)
			p.item.Text, p.item.Streaming = k.text, i == len(r.kept)-1
		}
	}
}

// replyEnded sets a reply's final text and reasoning from its Message, and the
// model that wrote it.
func (s *State) replyEnded(e core.ReplyEnded) {
	r := s.replies.of(e.Message.ID)
	if reasoning := thinkingOf(e.Message); reasoning != "" || r.thinking != nil {
		s.thinkingItem(r, e.Time).Text = reasoning
	}
	s.finishReply(r, e.Message, e.Time)
	if e.Model == "" {
		return
	}
	for _, item := range r.items() {
		item.Model = e.Model
	}
}

// replyCutOff sets the text of a reply that ends where it was cut off. Its
// Message leaves the reasoning out, so what was heard of it stays.
func (s *State) replyCutOff(e core.ReplyCutOff) {
	r := s.replies.of(e.Message.ID)
	s.finishReply(r, e.Message, e.Time)
	for _, p := range r.pieces {
		p.item.CutOff = true
	}
}

// finishReply sets what a reply says to the person from its Message, ends it,
// and makes an Item for each of its tool calls, where the model made it.
func (s *State) finishReply(r *reply, m models.Message, at time.Time) {
	told := saidIn(m)
	for len(r.pieces) > len(told) {
		s.dropLastPiece(r)
	}
	for i, final := range told {
		if i == len(r.pieces) {
			s.addPiece(r, final.stretch, at)
		}
		p := &r.pieces[i]
		p.stretch = final.stretch
		p.item.Text, p.item.Labeled = final.text, final.given != ""
		p.item.Phase = m.PhaseOf(models.ContentPart{Kind: models.ContentKindText, Phase: final.given})
	}
	s.replies.end(r, at)
	for i, c := range m.ToolCalls {
		s.toolCalled(c, at, r.after(i))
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
func (s *State) addPiece(r *reply, in stretch, at time.Time) {
	if n := len(r.pieces); n > 0 {
		r.pieces[n-1].item.Streaming = false
	}
	if in.calls > 0 {
		r.callMade()
	}
	item := s.add(&Item{Kind: ItemReply, At: r.at(at), Phase: r.phaseOf(in.given), Labeled: in.given != ""}, "reply:"+string(r.id))
	s.rules.byModel(item)
	r.pieces = append(r.pieces, piece{stretch: in, item: item})
}

// dropLastPiece takes back a piece that the reply's Message does not hold: a
// reply that was cut off keeps no call, so the texts around one are one.
func (s *State) dropLastPiece(r *reply) {
	last := len(r.pieces) - 1
	s.remove(r.pieces[last].item)
	r.pieces = r.pieces[:last]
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

// saidIn is what m says to the person, stretch by stretch: its text, and the
// notes a provider keeps with the reasoning, each a paragraph of its own.
func saidIn(m models.Message) []said {
	var out []said
	for _, p := range m.Parts {
		in, text := stretch{given: p.Phase, calls: p.AfterCalls}, p.Text
		switch {
		case p.Kind == models.ContentKindText:
		case p.Kind != models.ContentKindReasoning || p.Phase != models.TextPhaseCommentary:
			continue
		case len(out) > 0 && out[len(out)-1].stretch == in:
			text = "\n\n" + text
		}
		out = tell(out, in, text)
	}
	return out
}
