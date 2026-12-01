package gotato

import (
	"errors"
	"slices"

	"github.com/jinhuang712/gotato/core"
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
	text := fallback
	// [LIVENESS] a Public method that panics gives the fallback; this runs on worker and Session goroutines, and a panic there would end the process.
	_ = callHost("PublicError", func() error {
		if public, ok := errors.AsType[PublicError](err); ok {
			text = public.Public()
		}
		return nil
	})
	return text
}

// ToolSpec describes a Tool to the Model and to the Session: its unique ID,
// and the JSON Schema its arguments are checked against.
type ToolSpec = core.ToolSpec

// ToolEffect classifies a tool's side effects, ordered by impact:
// ToolEffectRead < ToolEffectWriteLocal < ToolEffectWriteExternal < ToolEffectDestructive.
type ToolEffect = core.ToolEffect

// The effects, by impact. ToolEffectUnspecified ranks as
// ToolEffectDestructive, so filters fail closed.
const (
	ToolEffectUnspecified   = core.ToolEffectUnspecified
	ToolEffectRead          = core.ToolEffectRead
	ToolEffectWriteLocal    = core.ToolEffectWriteLocal
	ToolEffectWriteExternal = core.ToolEffectWriteExternal
	ToolEffectDestructive   = core.ToolEffectDestructive
)

// ownResult returns produced with the fields of a ToolResult that Core owns
// taken from owned: CallID, Code, Executed, Spilled and LoadedTools. A Tool, a
// PostToolUse or a PreToolDecision writes the rest of a result. Only Core's own
// results list the Tools they loaded: search_tools, and the refusal of a call
// to a Tool that was not loaded; the caller passes their LoadedTools in owned.
// [DATA-LOSS] host code could name another call, say a call ran when it did not, point read_result at another Entry, or load a Tool.
func ownResult(produced, owned core.ToolResult) core.ToolResult {
	produced.CallID = owned.CallID
	produced.Executed = owned.Executed
	produced.Code = owned.Code
	produced.Spilled = nil
	if owned.Spilled != nil {
		spilled := *owned.Spilled
		produced.Spilled = &spilled
	}
	produced.LoadedTools = slices.Clone(owned.LoadedTools)
	return produced
}

// ToolUse is one call as Execute receives it: where in the Run it is, and the
// Tool's ID and arguments.
type ToolUse = core.ToolUse

// ToolProgressFunc reports a piece of text about a running Tool call.
type ToolProgressFunc = core.ToolProgressFunc
