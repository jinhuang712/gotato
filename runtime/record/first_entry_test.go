package record

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// The Messages a Record starts with are in its first Entry, so that is their
// number: in a new Record, in a fork, and in the log of a fork that an earlier
// version stored with the number 0.
func TestTheMessagesARecordStartsWithAreInItsFirstEntry(t *testing.T) {
	t.Parallel()
	question := models.UserMessage("history")
	question.ID = "m1"
	parent := New(WithMessages(question))
	stored := newSegmentBook()
	stored.keepPositions([]core.MessagePosition{{ID: "m1"}})
	for name, position := range map[string]func() (core.MessagePosition, bool){
		"a new Record": func() (core.MessagePosition, bool) { return parent.Position("m1") },
		"a fork":       func() (core.MessagePosition, bool) { return Fork(parent).Position("m1") },
		"a stored 0":   func() (core.MessagePosition, bool) { p, ok := stored.positions["m1"]; return p, ok },
	} {
		if got, ok := position(); !ok || got.Number != 1 {
			t.Errorf("%s: position = %+v, %v; want Entry 1", name, got, ok)
		}
	}
}
