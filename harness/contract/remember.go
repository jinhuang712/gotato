package contract

import "strings"

// RememberCommand starts a message that asks the Agent to propose rules from
// the conversation.
const RememberCommand = "/remember"

// The lines around what a RememberCommand tells the model to do.
const (
	rememberOpen  = "\n\n<remember_instructions>\n"
	rememberClose = "\n</remember_instructions>"
)

// JoinRemember returns the message of text, a RememberCommand as the person
// wrote it, followed by what it tells the model to do. SplitAttachments gives
// the text back alone.
func JoinRemember(text, instructions string) string {
	return strings.TrimRight(text, " \t\r\n") + rememberOpen + instructions + rememberClose
}

// withoutRemember is the inverse of JoinRemember: text as the person wrote it.
func withoutRemember(text string) string {
	if !strings.HasPrefix(strings.TrimSpace(text), RememberCommand) || !strings.HasSuffix(text, rememberClose) {
		return text
	}
	words, _, _ := strings.CutLast(text, rememberOpen)
	return words
}
