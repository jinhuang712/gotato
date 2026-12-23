package record

import (
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// unsettled is what a writer that stopped left open besides its Run, as the
// reader of its log found it. The Context holds the answer to each of them
// already; the next writer makes them facts (settle).
type unsettled struct {
	// cutOff are the replies that were streaming, as Cut-off replies.
	cutOff []models.Message
	// queued are the user messages it had accepted and not committed.
	queued []core.MessageQueued
}

// tellCutOff writes cut, the Cut-off reply the last writer left, as a fact, and
// after it the notice that tells the model the reply stops there: the model is
// sent a Cut-off reply only with that notice (core.ForModel).
func (s *Record) tellCutOff(cut models.Message) {
	written := s.number(core.ReplyCutOff{Header: s.header(), Message: cut.Clone(), Cause: codeInterrupted})
	notice, told := cutOffNotice(cut, codeInterrupted, false)
	if !told {
		return
	}
	notice.ID = cut.ID + "-cut-off"
	notice.Notice.CausedBy = written.Head().Number
	at := slices.IndexFunc(s.messages, func(m models.Message) bool { return m.ID == cut.ID })
	s.messages = slices.Insert(s.messages, at+1, notice)
	s.number(core.NoticeCommitted{Header: s.header(), Message: notice.Clone()})
}

// dropQueued ends the messages that a Writer that stopped left queued: each
// gets a message_dropped, so the Record never keeps a message that was accepted
// and is resolved by nothing.
func (s *Record) dropQueued(why core.DropWhy) {
	for _, queued := range s.left.queued {
		header := s.header()
		header.RunID = queued.RunID
		s.queue(core.MessageDropped{Header: header, MessageID: queued.MessageID, Source: queued.Source, Why: why})
	}
	s.left.queued = nil
}
