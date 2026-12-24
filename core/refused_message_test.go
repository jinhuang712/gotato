package core

import (
	"context"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A message that is refused waits nowhere, and the error says so, so whoever sent it
// can send it again without a second one.
func TestARefusedMessageDidNotRun(t *testing.T) {
	limits := DefaultLimits()
	limits.MaxFollowUpMessages, limits.MaxMessageBytes = 1, 1000
	session, err := NewSession(context.Background(), WithModel(&recordingModel{}), WithLimits(limits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	if err := session.FollowUp(t.Context(), models.UserMessage("waits")); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"a full queue": "one more", "a long text": strings.Repeat("long ", 1000)} {
		if err := session.FollowUp(t.Context(), models.UserMessage(text)); !models.IsCode(err, models.CodeLimitExceeded) || !models.NotRun(err) {
			t.Errorf("%s: %v, NotRun %v", name, err, models.NotRun(err))
		}
	}
}
