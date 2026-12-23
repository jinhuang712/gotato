package core

import (
	"errors"

	"github.com/jinhuang712/gotato/models"
)

// PublicError is an error whose text is safe to show the Model and every
// subscriber. A Tool returns one to say why it failed in words the Model can
// act on; any other error it returns becomes "tool failed" with a code.
type PublicError interface {
	error
	Public() string
}

// PublicText is the text of a failure that a client may read: the text of a
// PublicError that err is or wraps, else the fixed fallback. Any other error
// may carry what a client must not read, and stays on the Cause. A layer that
// builds a RuntimeError, a failed Result or a MergeResult from a foreign
// error takes its Message from here.
// [SECURITY] a foreign error can carry a host, a query or a secret that a client must not read.
func PublicText(err error, fallback string) string {
	public, ok := errors.AsType[PublicError](err)
	if !ok {
		return fallback
	}
	// [LIVENESS] a Public method that panics gives the fallback; this runs on worker and Session goroutines, and a panic there would end the process.
	text, panicked := hostValue("PublicError", public.Public)
	if panicked != nil {
		return fallback
	}
	return text
}

// ownResult returns produced with the fields of a ToolResult that Core owns
// taken from owned: CallID, Code, Executed and Spilled. A Tool, a PostToolUse
// or a PreToolDecision writes the rest of a result.
// [DATA-LOSS] host code could name another call, say a call ran when it did not, or point read_result at another Entry.
func ownResult(produced, owned models.ToolResult) models.ToolResult {
	produced.CallID = owned.CallID
	produced.Executed = owned.Executed
	produced.Code = owned.Code
	produced.Spilled = nil
	if owned.Spilled != nil {
		spilled := *owned.Spilled
		produced.Spilled = &spilled
	}
	return produced
}

// textContent is the Content of a Message or a Tool Result that holds one text.
func textContent(text string) []models.ContentPart {
	return []models.ContentPart{{Kind: models.ContentKindText, Text: text}}
}

// textResult is the Result of a call that did not go well, whose text is all it
// has to say: a provider is sent the Content, and a client reads the SafeError.
func textResult(call models.ToolCallID, status models.ToolResultStatus, text string) models.ToolResult {
	return models.ToolResult{CallID: call, Status: status, Content: textContent(text), SafeError: text}
}
