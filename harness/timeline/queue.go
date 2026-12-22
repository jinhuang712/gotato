package timeline

import (
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// NoteQueued remembers the text of a message this Client queued, by the ID the
// Daemon returned, because message_queued carries no text. It may come before
// or after the message_queued Event.
func (s *State) NoteQueued(id models.MessageID, text string) {
	for _, list := range [][]Queued{s.queue, s.dropped} {
		if i := indexOf(list, id); i >= 0 {
			list[i].Text, list[i].Files = contract.SplitAttachments(text)
			return
		}
	}
	s.notes[id] = text
}

// Queue returns the messages waiting.
func (s *State) Queue() []Queued { return slices.Clone(s.queue) }

// Dropped returns the messages dropped or refused, with why.
func (s *State) Dropped() []Queued { return slices.Clone(s.dropped) }

func (s *State) messageQueued(e core.MessageQueued) bool {
	if indexOf(s.queue, e.MessageID) >= 0 {
		return false
	}
	text, files := contract.SplitAttachments(s.takeNote(e.MessageID))
	s.queue = append(s.queue, Queued{ID: e.MessageID, Source: e.Source, Text: text, Files: files, At: e.Time})
	return true
}

func (s *State) messageCommitted(e core.MessageCommitted) bool {
	if i := indexOf(s.queue, e.Message.ID); i >= 0 {
		s.queue = slices.Delete(s.queue, i, i+1)
	}
	delete(s.notes, e.Message.ID)
	starts := s.fresh
	s.fresh = false
	if e.Message.Role != models.RoleUser {
		return true
	}
	text, files := contract.SplitAttachments(models.TextOf(e.Message))
	if s.run.Running && e.RunID == s.run.ID {
		s.nextOrigin.addMessage(text, files)
	}
	var agent *contract.AgentEnvelope
	if env, ok := contract.ParseAgentEnvelope(text); ok {
		agent = &env
	}
	item := &Item{Kind: ItemUser, At: e.Time, Source: string(e.Source), Text: text, Files: files, Agent: agent, Message: e.Message.ID, StartsRun: starts}
	if starts {
		s.past.starts(item, s.items)
	}
	s.add(item, "user:"+keyOf(string(e.Message.ID), e.Number))
	s.askedAnew(item)
	return true
}

// Steers can be committed together. A file-only message contributes
// its visible mark without replacing the other messages or leaking a path.
func (o *RequestOrigin) addMessage(text string, files []contract.Attachment) {
	if text == "" {
		for _, file := range files {
			o.appendText(file.Mark())
		}
		return
	}
	o.appendText(text)
}

func (o *RequestOrigin) appendText(text string) {
	if o.Prompt != "" {
		o.Prompt += "\n" + text
	} else {
		o.Prompt = text
	}
}

// whyWithdrawn is the why of a message the person took back.
const whyWithdrawn = "withdrawn"

// messageDropped moves a waiting message to the dropped ones. A dropped
// notice is not the Client's message, so it is not listed, and neither is a
// message the person took back.
func (s *State) messageDropped(id models.MessageID, source core.MessageSource, why string, at time.Time) bool {
	q := Queued{ID: id, Source: source, At: at}
	if i := indexOf(s.queue, id); i >= 0 {
		q = s.queue[i]
		s.queue = slices.Delete(s.queue, i, i+1)
	} else {
		q.Text, q.Files = contract.SplitAttachments(s.takeNote(id))
		if source == core.MessageSourceNotice {
			return false
		}
	}
	if why != whyWithdrawn {
		q.Why = why
		s.dropped = append(s.dropped, q)
	}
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
