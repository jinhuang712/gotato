package window

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
)

// A conversation that goes back while it is open shows what it stands on and
// the message sent in place of the old one, and nothing of what was left
// behind.
func TestAConversationThatGoesBackShowsWhereItStands(t *testing.T) {
	c := newChat(t)
	r := c.r
	c.say("first question", "first answer")
	kept := c.number
	c.say("second question", "second answer")
	c.say("third question", "third answer")
	r.until("the conversation shows", func() bool { return r.shows("third answer") })

	r.feed(core.SessionRewound{Header: c.head(""), Kept: kept})
	c.say("another question", "another answer")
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
