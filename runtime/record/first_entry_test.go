package record

import (
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// The Messages a Record starts with are in its first Entry, so that is their
// number, in a new Record and in a fork.
func TestTheMessagesARecordStartsWithAreInItsFirstEntry(t *testing.T) {
	t.Parallel()
	question := models.UserMessage("history")
	question.ID = "m1"
	parent := New(WithMessages(question))
	for name, rec := range map[string]*Record{"a new Record": parent, "a fork": Fork(parent)} {
		if got, ok := rec.Position("m1"); !ok || got.Number != 1 {
			t.Errorf("%s: position = %+v, %v; want Entry 1", name, got, ok)
		}
	}
}
