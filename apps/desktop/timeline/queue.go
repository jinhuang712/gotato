package timeline

import (
	"slices"
	"time"

	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"
)

// NoteQueued remembers the text of a message this Client queued, by the ID the
// Daemon returned, because message_queued carries no text. It may come before
// or after the message_queued Event.
func (s *State) NoteQueued(id models.MessageID, text string) {
	for _, list := range [][]Queued{s.queue, s.dropped} {
		if i := indexOf(list, id); i >= 0 {
			list[i].Text = text
			return
		}
	}
	s.notes[id] = text
}

// Queue returns the messages waiting.
func (s *State) Queue() []Queued { return slices.Clone(s.queue) }

// Dropped returns the messages dropped or refused, with why.
func (s *State) Dropped() []Queued { return slices.Clone(s.dropped) }

// ClearDropped forgets the messages dropped, once a view has shown them.
func (s *State) ClearDropped() { s.dropped = nil }

func (s *State) messageQueued(e gotato.MessageQueued) bool {
	if indexOf(s.queue, e.MessageID) >= 0 {
		return false
	}
	s.queue = append(s.queue, Queued{ID: e.MessageID, Source: e.Source, Text: s.takeNote(e.MessageID), At: e.Time})
	return true
}

func (s *State) messageCommitted(e gotato.MessageCommitted) bool {
	if i := indexOf(s.queue, e.Message.ID); i >= 0 {
		s.queue = slices.Delete(s.queue, i, i+1)
	}
	delete(s.notes, e.Message.ID)
	if e.Message.Role != models.RoleUser {
		return true
	}
	s.add(&Item{Kind: ItemUser, At: e.Time, Source: string(e.Source), Text: models.TextOf(e.Message)},
		"user:"+keyOf(string(e.Message.ID), e.Number))
	return true
}

// messageDropped moves a waiting message to the dropped ones. A dropped
// notice is not the Client's message, so it is not listed.
func (s *State) messageDropped(id models.MessageID, source gotato.MessageSource, why string, at time.Time) bool {
	q := Queued{ID: id, Source: source, At: at, Why: why, Text: s.takeNote(id)}
	if i := indexOf(s.queue, id); i >= 0 {
		q.Text = s.queue[i].Text
		q.At = s.queue[i].At
		s.queue = slices.Delete(s.queue, i, i+1)
	} else if source == gotato.MessageSourceNotice {
		return false
	}
	s.dropped = append(s.dropped, q)
	return true
}

func (s *State) takeNote(id models.MessageID) string {
	text := s.notes[id]
	delete(s.notes, id)
	return text
}

func indexOf(list []Queued, id models.MessageID) int {
	return slices.IndexFunc(list, func(q Queued) bool { return q.ID == id })
}
