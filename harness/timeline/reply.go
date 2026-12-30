package timeline

import (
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
		s.say(r, r.writing(e.AfterCalls, e.Time), said{given: e.Phase, note: true, text: e.Text}, e.Time)
		return
	}
	item := s.thinkingItem(r, r.writing(e.AfterCalls, e.Time), e.Time)
	item.Text += e.Text
	item.Streaming = true
	s.replies.stream(r)
}

func (s *State) textDelta(e core.TextDelta) {
	r := s.replies.of(e.MessageID)
	switch {
	case r.done:
	case e.Text == "":
		r.step(e.AfterCalls).labelLast(e.Phase)
	default:
		s.say(r, r.writing(e.AfterCalls, e.Time), said{given: e.Phase, text: e.Text}, e.Time)
	}
}

// say adds a delta of what a step says to the person: to its last piece, or to a
// new one when another stretch begins.
func (s *State) say(r *reply, st *step, delta said, at time.Time) {
	st.endThinking(at)
	s.replies.stream(r)
	if n := len(st.pieces); n == 0 || st.pieces[n-1].stretch != delta.stretch {
		if blank(delta.text) {
			return
		}
		s.addPiece(r, st, delta.stretch, at)
	}
	item := st.pieces[len(st.pieces)-1].item
	item.Text += delta.text
	item.Streaming = true
}

// replyPartKept takes the text the kept parts of a step add up to when it is
// longer than what the Items hold, which restores a reply after a reattach.
func (s *State) replyPartKept(e core.ReplyPartKept) {
	r := s.replies.of(e.MessageID)
	if r.done {
		return
	}
	st := r.writing(e.AfterCalls, e.Time)
	st.keep(e)
	s.replies.stream(r)
	if st.keptReasoning != "" && (st.thinking == nil || len(st.keptReasoning) > len(st.thinking.Text)) {
		item := s.thinkingItem(r, st, e.Time)
		item.Text, item.Streaming = st.keptReasoning, true
	}
	for i, k := range st.kept {
		if i == len(st.pieces) {
			s.addPiece(r, st, k.stretch, e.Time)
		}
		p := st.pieces[i]
		if p.stretch == k.stretch && len(k.text) > len(p.item.Text) {
			st.endThinking(e.Time)
			p.item.Text, p.item.Streaming = k.text, i == len(st.kept)-1
		}
	}
}

// replyEnded sets a reply's final text and reasoning from its Message, makes an
// Item for each of its tool calls, where the model made it, and says which model
// wrote it.
func (s *State) replyEnded(e core.ReplyEnded) {
	r := s.replies.of(e.Message.ID)
	r.stepsOf(e.Message)
	for _, st := range r.steps {
		if reasoning := thinkingOf(e.Message, st.calls); reasoning != "" || st.thinking != nil {
			s.thinkingItem(r, st, e.Time).Text = reasoning
		}
		s.finishStep(r, st, e.Message, saidIn(e.Message, st.calls), e.Time)
	}
	s.replies.end(r, e.Time)
	for i, c := range e.Message.ToolCalls {
		s.toolCalled(c, e.Time, r.after(i))
	}
	if e.Model == "" {
		return
	}
	for _, item := range r.items() {
		item.Model = e.Model
	}
}

// replyCutOff sets the text of a reply that ends where it was cut off. Its
// Message holds the text alone, as one. What was heard of the reasoning stays,
// and with it the notes for the person.
func (s *State) replyCutOff(e core.ReplyCutOff) {
	r := s.replies.of(e.Message.ID)
	r.stepsOf(e.Message)
	for _, st := range r.steps {
		s.finishStep(r, st, e.Message, st.withNotes(saidIn(e.Message, st.calls)), e.Time)
		for _, p := range st.pieces {
			p.item.CutOff = true
		}
	}
	s.replies.end(r, e.Time)
}

// finishStep makes what a step says to the person what its reply's Message told:
// a piece the Message does not hold is taken back, and one that is missing is
// made.
func (s *State) finishStep(r *reply, st *step, m models.Message, told []said, at time.Time) {
	held := min(len(told), len(st.pieces))
	for _, p := range st.pieces[held:] {
		s.remove(p.item)
	}
	st.pieces = st.pieces[:held]
	for i, final := range told {
		if i == len(st.pieces) {
			s.addPiece(r, st, final.stretch, at)
		}
		p := &st.pieces[i]
		p.stretch = final.stretch
		p.item.Text, p.item.Labeled = final.text, final.given != ""
		p.item.Phase = m.PhaseOf(models.ContentPart{Kind: models.ContentKindText, Phase: final.given})
	}
}

// thinkingItem returns the thinking Item of a step, made before its first piece.
func (s *State) thinkingItem(r *reply, st *step, at time.Time) *Item {
	if st.thinking != nil {
		return st.thinking
	}
	next := r.after(st.calls)
	if len(st.pieces) > 0 {
		next = st.pieces[0].item
	}
	st.since = at
	if st.calls == 0 {
		st.since = r.started
	}
	st.thinking = s.insertBefore(&Item{Kind: ItemThinking, At: r.at(at)}, "thinking:"+string(r.id), next)
	s.rules.byModel(st.thinking)
	return st.thinking
}

// addPiece starts the next piece of what a step says to the person, which ends
// the one before it.
func (s *State) addPiece(r *reply, st *step, in stretch, at time.Time) {
	if n := len(st.pieces); n > 0 {
		st.pieces[n-1].item.Streaming = false
	}
	if st.calls > 0 {
		r.callMade()
	}
	item := &Item{Kind: ItemReply, At: r.at(at), Phase: r.phaseOf(in.given), Labeled: in.given != ""}
	item.Elapsed = at.Sub(item.At)
	st.pieces = append(st.pieces, piece{stretch: in, item: s.insertBefore(item, "reply:"+string(r.id), r.after(st.calls))})
	s.rules.byModel(item)
}
