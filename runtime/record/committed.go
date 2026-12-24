package record

import (
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// committedIn returns the Messages that the entries of the Record id up to the
// number end committed, each once, without those that a rewind had left behind
// by then. A spilled result among them names that Record, which epoch belongs to.
func committedIn(entries []Entry, id, epoch string, end uint64) (messages []models.Message, err error) {
	history, err := historyAt(entries, id, end)
	if err != nil {
		return nil, err
	}
	seen := map[models.MessageID]bool{}
	for _, entry := range history {
		event, err := entry.Event(models.SessionID(id))
		if err != nil {
			return nil, err
		}
		message, ok := messageOf(event)
		if !ok || (message.ID != "" && seen[message.ID]) {
			continue
		}
		seen[message.ID] = true
		messages = append(messages, message)
	}
	return spillsOf(messages, id, epoch), nil
}

// messageOf returns the Message a commit Event carries.
func messageOf(event core.Event) (models.Message, bool) {
	switch e := event.(type) {
	case core.MessageCommitted:
		return e.Message, true
	case core.NoticeCommitted:
		return e.Message, true
	case core.ReplyEnded:
		return e.Message, true
	case core.ReplyCutOff:
		return e.Message, true
	case core.ToolResultCommitted:
		return e.Message, true
	}
	return models.Message{}, false
}
