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
	dropped []lostMessage
	// notes are the texts NoteQueued gave of messages no Event named yet.
	notes map[models.MessageID]string
	// aside are the messages that neither wait nor were dropped as far as the person
	// goes: those another Agent sent, and the dropped ones the person put away.
	aside map[models.MessageID]bool
}

// lostMessage is a message that was dropped or refused. past says that a Run
// started since.
type lostMessage struct {
	Queued

	past bool
}

func newMailbox() mailbox {
	return mailbox{notes: map[models.MessageID]string{}, aside: map[models.MessageID]bool{}}
}

// NoteQueued remembers the text of a message this Client queued, by the ID the
// Daemon returned, because message_queued carries no text. It may come before
// or after the message_queued Event.
func (s *State) NoteQueued(id models.MessageID, text string) { s.mail.note(id, text) }

// Renew returns an empty State to take the place of s, for the Events of the
// same conversation from the first on. It keeps what no Event carries: the texts
// NoteQueued gave of the messages that wait or were dropped, and which of these
// PutAwayDropped put away.
func Renew(s *State) *State {
	next := New()
	next.mail.notes, next.mail.aside = s.mail.texts(), maps.Clone(s.mail.aside)
	return next
}

// Queue returns the messages of the person that wait.
func (s *State) Queue() []Queued {
	return slices.DeleteFunc(slices.Clone(s.mail.queue), func(q Queued) bool { return s.mail.aside[q.ID] })
}

// Dropped returns the messages of the person that were dropped or refused, with
// why, but for those put away. One with no text, which this Client can only tell
// of, is not told of again once another Run started.
func (s *State) Dropped() []Queued {
	var dropped []Queued
	for _, m := range s.mail.dropped {
		if !s.mail.aside[m.ID] && (!m.past || m.hasText()) {
			dropped = append(dropped, m.Queued)
		}
	}
	return dropped
}

// PutAwayDropped takes the messages out of Dropped that are in it now.
func (s *State) PutAwayDropped() {
	for _, m := range s.mail.dropped {
		s.mail.aside[m.ID] = true
	}
}

// hasText reports whether NoteQueued gave the message's text.
func (q *Queued) hasText() bool { return q.Text != "" || len(q.Files) > 0 }

func (m *mailbox) note(id models.MessageID, text string) {
	if q := m.find(id); q != nil {
		q.Text, q.Files = contract.SplitAttachments(text)
		return
	}
	m.notes[id] = text
}

// find returns the message id among those that wait or were dropped, or nil.
func (m *mailbox) find(id models.MessageID) *Queued {
	if i := m.waiting(id); i >= 0 {
		return &m.queue[i]
	}
	for i := range m.dropped {
		if m.dropped[i].ID == id {
			return &m.dropped[i].Queued
		}
	}
	return nil
}

// runStarted notes that a Run started since the messages were dropped.
func (m *mailbox) runStarted() {
	for i := range m.dropped {
		m.dropped[i].past = true
	}
}

// texts are the texts the Client gave of the messages not in the conversation.
func (m *mailbox) texts() map[models.MessageID]string {
	texts := maps.Clone(m.notes)
	keep := func(q *Queued) {
		if q.hasText() {
			texts[q.ID] = contract.JoinAttachments(q.Text, q.Files)
		}
	}
	for i := range m.queue {
		keep(&m.queue[i])
	}
	for i := range m.dropped {
		keep(&m.dropped[i].Queued)
	}
	return texts
}

// asked puts the message id aside when the request that sent it was no person's.
func (m *mailbox) asked(id models.MessageID, requestID string) {
	if contract.ByAgent(requestID) {
		m.aside[id] = true
	}
}

func (m *mailbox) queued(e core.MessageQueued) {
	if m.waiting(e.MessageID) >= 0 {
		return
	}
	text, files := contract.SplitAttachments(m.takeNote(e.MessageID))
	m.queue = append(m.queue, Queued{ID: e.MessageID, Source: e.Source, Text: text, Files: files, At: e.Time})
}

// committed takes out a message that is part of the conversation now.
func (m *mailbox) committed(id models.MessageID) {
	if i := m.waiting(id); i >= 0 {
		m.queue = slices.Delete(m.queue, i, i+1)
	}
	delete(m.notes, id)
}

// drop moves a waiting message to the dropped ones. A dropped notice is not
// the Client's message, so it is not listed, and neither is a message the
// person took back.
func (m *mailbox) drop(id models.MessageID, source core.MessageSource, why string, at time.Time) {
	q := Queued{ID: id, Source: source, At: at}
	if i := m.waiting(id); i >= 0 {
		q = m.queue[i]
		m.queue = slices.Delete(m.queue, i, i+1)
	} else {
		q.Text, q.Files = contract.SplitAttachments(m.takeNote(id))
		if source == core.MessageSourceNotice {
			return
		}
	}
	if why != string(core.DropWhyWithdrawn) {
		q.Why = why
		m.dropped = append(m.dropped, lostMessage{Queued: q})
	}
}

func (m *mailbox) takeNote(id models.MessageID) string {
	text := m.notes[id]
	delete(m.notes, id)
	return text
}

// waiting is the place of the message id among those that wait, or -1.
func (m *mailbox) waiting(id models.MessageID) int {
	return slices.IndexFunc(m.queue, func(q Queued) bool { return q.ID == id })
}
