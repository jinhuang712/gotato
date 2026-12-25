package window

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// A model may end its Run after its reasoning alone. The conversation says so
// under the work, where the reply would stand.
func TestARunWithNoReplySaysSo(t *testing.T) {
	k := newTalk(t)
	k.exchange("Rename the function", "Renamed.")
	k.wantOmits("after a reply", "Ended without a reply")
	k.arrives("Are the tests green?")
	k.feed(core.ReplyEnded{Header: k.head(), Message: models.Message{ID: "thought", Role: models.RoleAssistant,
		Parts: []models.ContentPart{{Kind: models.ContentKindReasoning, Text: "They are."}}}})
	k.feed(core.RunEnded{Header: k.head(), Status: core.RunStatusCompleted})
	k.rest()
	k.wantSays("after reasoning alone", "Ended without a reply")
	snap(t, "no-reply", snapWidth, snapHeight, k.app.View)
}
