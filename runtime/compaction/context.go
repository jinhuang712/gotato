package compaction

import (
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// sessionHeader is the Header of an Event about the Session itself.
func sessionHeader(s SegmentStore) core.Header {
	return core.NewHeader(models.SessionID(s.ID()), "", 0)
}

// cloneAll copies Messages deeply, so a part cannot change what the frame keeps.
func cloneAll(messages []models.Message) []models.Message {
	out := make([]models.Message, len(messages))
	for i, message := range messages {
		out[i] = message.Clone()
	}
	return out
}
