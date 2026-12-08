package record

import (
	"context"
	"errors"
	"math"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// committedMessages reads back the Messages that Entries from to to (both
// included) of Record id committed, in order, as they were: this is how a
// Segment's originals are read once the Context holds only its rendering. A
// Message the log holds twice is returned once, and one that a rewind left
// behind is not returned.
//
// complete is false when the range cannot be read in full: from is 0 (the
// Segment did not record where its Messages are), the Record is gone, or the
// Entries at the start of the range were removed, which a team does when it
// prunes the log before a Checkpoint. What was left is still returned.
func committedMessages(ctx context.Context, log EntryLog, id string, from, to uint64) (messages []models.Message, complete bool, err error) {
	if from == 0 || to < from {
		return nil, false, nil
	}
	entries, err := log.Log(ctx, id, from-1, int(min(to-from+1, math.MaxInt32)))
	if errors.Is(err, ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	complete = len(entries) > 0 && entries[0].Seq == from
	messages, err = committedIn(entries, id, to)
	if err != nil {
		return nil, false, err
	}
	return messages, complete, nil
}

// committedIn returns the Messages that entries up to to committed, each once,
// without those that a rewind had left behind by then.
func committedIn(entries []Entry, id string, to uint64) (messages []models.Message, err error) {
	history, err := historyAt(entries, id, to)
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
	return messages, nil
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
