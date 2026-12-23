package timeline

import (
	"maps"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// mailbox holds the messages that are not in the conversation: the queue of
// those waiting, and those that never got there.
type mailbox struct {
	queue   []Queued
	dropped []Queued
	// notes are the texts NoteQueued gave of messages no Event named yet.
	notes map[models.MessageID]string
}

func newMailbox() mailbox { return mailbox{notes: map[models.MessageID]string{}} }

// NoteQueued remembers the text of a message this Client queued, by the ID the
// Daemon returned, because message_queued carries no text. It may come before
// or after the message_queued Event.
func (s *State) NoteQueued(id models.MessageID, text string) { s.mail.note(id, text) }

// Renew returns an empty State to take the place of s, for the Events of the
// same conversation from the first on. It keeps the texts NoteQueued gave of
// the messages that wait or were dropped, because no Event carries them.
func Renew(s *State) *State {
	next := New()
	next.mail.notes = s.mail.texts()
	return next
}

// Queue returns the messages waiting.
func (s *State) Queue() []Queued { return slices.Clone(s.mail.queue) }

// Dropped returns the messages dropped or refused, with why.
func (s *State) Dropped() []Queued { return slices.Clone(s.mail.dropped) }

func (m *mailbox) note(id models.MessageID, text string) {
	for _, list := range [][]Queued{m.queue, m.dropped} {
		if i := indexOf(list, id); i >= 0 {
			list[i].Text, list[i].Files = contract.SplitAttachments(text)
			return
		}
	}
	m.notes[id] = text
}

// texts are the texts the Client gave of the messages not in the conversation.
func (m *mailbox) texts() map[models.MessageID]string {
	texts := maps.Clone(m.notes)
	for _, q := range slices.Concat(m.queue, m.dropped) {
		if q.Text != "" || len(q.Files) > 0 {
			texts[q.ID] = contract.JoinAttachments(q.Text, q.Files)
		}
	}
	return texts
}

func (m *mailbox) queued(e core.MessageQueued) bool {
	if indexOf(m.queue, e.MessageID) >= 0 {
		return false
	}
	text, files := contract.SplitAttachments(m.takeNote(e.MessageID))
	m.queue = append(m.queue, Queued{ID: e.MessageID, Source: e.Source, Text: text, Files: files, At: e.Time})
	return true
}

// committed takes out a message that is part of the conversation now.
func (m *mailbox) committed(id models.MessageID) {
	if i := indexOf(m.queue, id); i >= 0 {
		m.queue = slices.Delete(m.queue, i, i+1)
	}
	delete(m.notes, id)
}

// whyWithdrawn is the why of a message the person took back.
const whyWithdrawn = "withdrawn"

// drop moves a waiting message to the dropped ones. A dropped notice is not
// the Client's message, so it is not listed, and neither is a message the
// person took back.
func (m *mailbox) drop(id models.MessageID, source core.MessageSource, why string, at time.Time) bool {
	q := Queued{ID: id, Source: source, At: at}
	if i := indexOf(m.queue, id); i >= 0 {
		q = m.queue[i]
		m.queue = slices.Delete(m.queue, i, i+1)
	} else {
		q.Text, q.Files = contract.SplitAttachments(m.takeNote(id))
		if source == core.MessageSourceNotice {
			return false
		}
	}
	if why != whyWithdrawn {
		q.Why = why
		m.dropped = append(m.dropped, q)
	}
	return true
}

func (m *mailbox) takeNote(id models.MessageID) string {
	text := m.notes[id]
	delete(m.notes, id)
	return text
}

func indexOf(list []Queued, id models.MessageID) int {
	return slices.IndexFunc(list, func(q Queued) bool { return q.ID == id })
}
