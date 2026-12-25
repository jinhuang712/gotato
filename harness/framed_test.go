package harness

import (
	"regexp"

	"github.com/jinhuang712/gotato/models"
)

// framed is a message that no person wrote as a model reads it, which has the
// text alone.
type framed struct{ From, ReplyTo, Body string }

// frameLine is the line that says who sent the message, with the line of advice
// under that of a send.
var frameLine = regexp.MustCompile(`(?s)(?:^|\n)\[(?:agent_message from|spawn_callback session)=(\S+) \w+=\w+(?: reply_to=(\S+))?\]\n(?:\([^\n]*\)\n\n)?(.*)$`)

// framedIn is the message that text holds, or none when a person wrote it.
func framedIn(text string) (message framed, ok bool) {
	m := frameLine.FindStringSubmatch(text)
	if m == nil {
		return framed{}, false
	}
	return framed{From: m[1], ReplyTo: m[2], Body: m[3]}, true
}

// framedOf is framedIn for the text of a message.
func framedOf(message models.Message) (framed, bool) { return framedIn(models.TextOf(message)) }
