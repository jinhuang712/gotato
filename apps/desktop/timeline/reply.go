package timeline

import (
	"time"

	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"
)

// reply is one model reply being folded: its thinking and reply Items, and
// the text its kept parts add up to.
type reply struct {
	id            models.MessageID
	thinking      *Item
	text          *Item
	started       time.Time
	kept          string
	keptReasoning string
	thought       bool
	streaming     bool
	done          bool
}

func (s *State) replyFor(id models.MessageID) *reply {
	r := s.replies[id]
	if r == nil {
		r = &reply{id: id}
		s.replies[id] = r
	}
	return r
}

func (s *State) replyStarted(e gotato.ReplyStarted) bool {
	s.closeOpen(e.Time)
	r := s.replyFor(e.MessageID)
	r.started = e.Time
	s.open = r
	return false
}

func (s *State) reasoningDelta(e gotato.ReasoningDelta) bool {
	r := s.replyFor(e.MessageID)
	if r.done {
		return false
	}
	item := s.thinkingItem(r, e.Time)
	item.Text += e.Text
	item.Streaming = true
	r.streaming = true
	s.open = r
	return true
}

func (s *State) textDelta(e gotato.TextDelta) bool {
	r := s.replyFor(e.MessageID)
	if r.done {
		return false
	}
	s.endThinking(r, e.Time)
	item := s.replyItem(r, e.Time)
	item.Text += e.Text
	item.Streaming = true
	r.streaming = true
	s.open = r
	return true
}

// replyPartKept takes the text the kept parts add up to when it is longer than
// what the Items hold, which restores a reply after a reattach.
func (s *State) replyPartKept(e gotato.ReplyPartKept) bool {
	r := s.replyFor(e.MessageID)
	if r.done {
		return false
	}
	r.kept += e.Text
	r.keptReasoning += e.Reasoning
	r.streaming = true
	s.open = r
	changed := false
	if r.keptReasoning != "" && (r.thinking == nil || len(r.keptReasoning) > len(r.thinking.Text)) {
		item := s.thinkingItem(r, e.Time)
		item.Text, item.Streaming, changed = r.keptReasoning, true, true
	}
	if r.kept != "" && (r.text == nil || len(r.kept) > len(r.text.Text)) {
		item := s.replyItem(r, e.Time)
		item.Text, item.Streaming, changed = r.kept, true, true
	}
	return changed
}

// finishReply sets a reply's final text and reasoning from its Message, and
// makes an Item for each of its tool calls.
func (s *State) finishReply(m models.Message, model string, cutOff bool, at time.Time) bool {
	r := s.replyFor(m.ID)
	if reasoning := models.ReasoningOf(m); reasoning != "" || r.thinking != nil {
		item := s.thinkingItem(r, at)
		item.Text = reasoning
	}
	if text := models.TextOf(m); text != "" || r.text != nil {
		item := s.replyItem(r, at)
		item.Text = text
		item.CutOff = cutOff
	}
	for _, item := range []*Item{r.thinking, r.text} {
		if item != nil && model != "" {
			item.Model = model
		}
	}
	s.endReply(r, at)
	for _, c := range m.ToolCalls {
		s.toolCalled(c, at)
	}
	return true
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
	for _, item := range []*Item{r.thinking, r.text} {
		if item != nil {
			item.Streaming = false
		}
	}
	r.streaming = false
	r.done = true
	if s.open == r {
		s.open = nil
	}
}

// endThinking fixes how long the reply thought, once.
func (s *State) endThinking(r *reply, at time.Time) {
	if r.thought || r.thinking == nil {
		return
	}
	r.thought = true
	if !r.started.IsZero() {
		r.thinking.Elapsed = at.Sub(r.started)
	}
}

// thinkingItem returns the reply's thinking Item, made before its reply Item.
func (s *State) thinkingItem(r *reply, at time.Time) *Item {
	if r.thinking == nil {
		item := &Item{Kind: ItemThinking, At: r.at(at)}
		r.thinking = s.insertBefore(item, "thinking:"+string(r.id), r.text)
	}
	return r.thinking
}

func (s *State) replyItem(r *reply, at time.Time) *Item {
	if r.text == nil {
		r.text = s.add(&Item{Kind: ItemReply, At: r.at(at)}, "reply:"+string(r.id))
	}
	return r.text
}

// at returns the time of the reply's reply_started, or fallback when none
// came, so a replay without the deltas stamps its Items the same.
func (r *reply) at(fallback time.Time) time.Time {
	if r.started.IsZero() {
		return fallback
	}
	return r.started
}
