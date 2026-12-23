package core

import (
	"testing"

	"github.com/jinhuang712/gotato/models"
)

func TestAMessagePutBackKeepsItsPlaceAmongTheOthers(t *testing.T) {
	t.Parallel()
	q := &controlQueue{}
	q.limitTo(Limits{MaxSteerMessages: 4, MaxFollowUpMessages: 4, MaxNotices: 4})
	q.put(control{message: models.Message{ID: "follow"}, source: MessageSourceFollowUp}, kindFollowUp)
	q.put(control{message: models.Message{ID: "steer"}, source: MessageSourceSteer}, kindSteer)

	// A Run between Turns takes the Steer and leaves the FollowUp, then fails
	// before it commits the Steer.
	taken := q.takeBetweenTurns()
	if len(taken.items) != 1 || taken.items[0].message.ID != "steer" {
		t.Fatalf("took %+v, want the Steer only", taken.items)
	}
	taken.putBack()

	var got []models.MessageID
	for _, c := range q.drain(everyControl) {
		got = append(got, c.message.ID)
	}
	if len(got) != 2 || got[0] != "follow" || got[1] != "steer" {
		t.Fatalf("queue order %v, want [follow steer], the order they were accepted", got)
	}
}
