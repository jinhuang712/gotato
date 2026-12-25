package timeline

import (
	"cmp"
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// mailbox holds the messages of the person that are not in the conversation: the
// queue of those waiting, and those that were dropped from it. A message that
// another Agent sent is in neither.
type mailbox struct {
	queue   []Queued
	dropped []lostMessage
	// aside are the dropped messages that the person hears of no more.
	aside map[models.MessageID]bool
	// known are the messages in the mailbox of the State before Renew.
	known map[models.MessageID]bool
}

// lostMessage is a message that was dropped. past says that a Run started since.
type lostMessage struct {
	Queued

	past bool
}

func newMailbox() mailbox {
	return mailbox{aside: map[models.MessageID]bool{}, known: map[models.MessageID]bool{}}
}

// Renew returns an empty State to take the place of s, for the Events of the
// same conversation from the first on. It keeps what no Event carries: which of
// the messages that were dropped the person was told of, and which they put away.
func Renew(s *State) *State {
	next := New()
	next.mail.aside, next.mail.known = maps.Clone(s.mail.aside), maps.Clone(s.mail.known)
	for i := range s.mail.queue {
		next.mail.known[s.mail.queue[i].ID] = true
	}
	for i := range s.mail.dropped {
		next.mail.known[s.mail.dropped[i].ID] = true
	}
	return next
}

// Queue returns the messages of the person that wait.
func (s *State) Queue() []Queued { return slices.Clone(s.mail.queue) }

// Dropped returns the messages of the person that were dropped, with why, but for
// those put away.
func (s *State) Dropped() []Queued {
	var dropped []Queued
	for i := range s.mail.dropped {
		if m := &s.mail.dropped[i]; !s.mail.aside[m.ID] {
			dropped = append(dropped, m.Queued)
		}
	}
	return dropped
}

// PutAwayDropped takes the messages out of Dropped that are in it now.
func (s *State) PutAwayDropped() { s.mail.putAway(func(*lostMessage) bool { return true }) }

// PutAwayPast takes the messages out of Dropped that are no news to a Client which
// has read the Events from the first on: a Run started since each was dropped, and
// the State before Renew did not hold it.
func (s *State) PutAwayPast() {
	s.mail.putAway(func(lost *lostMessage) bool { return lost.past && !s.mail.known[lost.ID] })
}

func (m *mailbox) putAway(is func(*lostMessage) bool) {
	for i := range m.dropped {
		if lost := &m.dropped[i]; is(lost) {
			m.aside[lost.ID] = true
		}
	}
}

// runStarted notes that a Run started since the messages were dropped.
func (m *mailbox) runStarted() {
	for i := range m.dropped {
		m.dropped[i].past = true
	}
}

func (m *mailbox) queued(e core.MessageQueued) {
	if contract.ByAgent(e.RequestID) {
		return
	}
	text, files := contract.SplitAttachments(models.TextOf(e.Message))
	m.queue = append(m.queue, Queued{ID: e.Message.ID, Source: e.Source, Text: cmp.Or(text, contract.Marks(files)), Files: files, At: e.Time})
}

// take takes the message id out of the queue, and reports whether it was there.
func (m *mailbox) take(id models.MessageID) (Queued, bool) {
	i := slices.IndexFunc(m.queue, func(q Queued) bool { return q.ID == id })
	if i < 0 {
		return Queued{}, false
	}
	taken := m.queue[i]
	m.queue = slices.Delete(m.queue, i, i+1)
	return taken, true
}

// drop moves a waiting message to the dropped ones, unless the person took it back.
func (m *mailbox) drop(e core.MessageDropped) {
	lost, waited := m.take(e.MessageID)
	if !waited || e.Why == core.DropWhyWithdrawn {
		return
	}
	lost.Why = e.Why
	m.dropped = append(m.dropped, lostMessage{Queued: lost})
}
