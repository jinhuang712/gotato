package testkit

import (
	"strconv"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// NewRecord creates a Session Record pre-populated with alternating user and
// assistant text Messages, e.g. NewRecord("hi", "hello", "how are you?").
func NewRecord(turns ...string) *record.Record {
	s := record.New()
	for i, text := range turns {
		var message models.Message
		if i%2 == 0 {
			message = models.UserMessage(text)
		} else {
			message = models.AssistantMessage(text)
			message.StopReason = models.StopReasonEndTurn
		}
		message.ID = models.MessageID("fixture-" + strconv.Itoa(i+1))
		// A Record that is not stored takes every Message: Append returns nil.
		_ = s.Append(message)
	}
	return s
}
