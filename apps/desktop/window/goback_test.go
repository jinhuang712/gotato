package window

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// A conversation that goes back while it is open shows what it stands on and
// the message sent in place of the old one, and nothing of what was left
// behind.
func TestAConversationThatGoesBackShowsWhereItStands(t *testing.T) {
	r := newRig(t)
	r.app.sessions.Set([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	number := uint64(0)
	head := func(run models.RunID) core.Header {
		h := core.NewHeader("s1", run, 1)
		number++
		h.Number = number
		return h
	}
	say := func(prompt, reply string) {
		run := models.RunID("run-" + prompt)
		for _, e := range []core.Event{
			core.RunStarted{Header: head(run)},
			core.MessageCommitted{Header: head(run), Message: models.UserMessage(prompt), Source: "prompt"},
			core.ReplyEnded{Header: head(run), Message: models.Message{
				ID: models.MessageID("m-" + prompt), Role: models.RoleAssistant,
				Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: reply}},
			}},
			core.RunEnded{Header: head(run), Status: core.RunStatusCompleted},
		} {
			r.feed(e)
		}
	}
	say("first question", "first answer")
	kept := number
	say("second question", "second answer")
	say("third question", "third answer")
	r.until("the conversation shows", func() bool { return r.shows("third answer") })

	r.feed(core.SessionRewound{Header: head(""), Kept: kept})
	say("another question", "another answer")
	r.until("the new answer shows", func() bool { return r.shows("another answer") })
	for text, want := range map[string]bool{
		"first question": true, "first answer": true, "another question": true,
		"second question": false, "second answer": false, "third question": false, "third answer": false,
	} {
		if r.shows(text) != want {
			t.Errorf("the window shows %q = %v, want %v", text, !want, want)
		}
	}
}
