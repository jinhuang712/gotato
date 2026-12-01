package models

// SearchToolName is the local name of the built-in Tool the Model loads Tools
// with. Its description is the catalog. It is visible while any ToolSet is
// installed with WithToolSet or WithFoldedToolSet, even when that ToolSet is
// unavailable now or holds no Tool the Session may load.
const SearchToolName = "search_tools"

// ToolSpec describes a Tool to the Model and to the Session. ID is the Tool's
// unique name; InputSchema is the JSON Schema its arguments are checked against
// before Execute runs. A Sequential Tool never runs beside another Tool of the
// same Turn.
type ToolSpec struct {
	ID           string            `json:"id"`
	Name         string            `json:"name,omitempty"`
	Description  string            `json:"description,omitempty"`
	InputSchema  []byte            `json:"input_schema,omitempty"`
	OutputSchema []byte            `json:"output_schema,omitempty"`
	Sequential   bool              `json:"sequential,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"`
	// Effect classifies what the tool changes. Core copies it into ToolUse,
	// and a Session built WithMaxEffect hides every tool above its cap.
	Effect ToolEffect `json:"effect,omitempty"`
}

// ToolEffect classifies a tool's side effects, ordered by impact:
// ToolEffectRead < ToolEffectWriteLocal < ToolEffectWriteExternal < ToolEffectDestructive.
// An application uses it to choose the tools an agent loads, or to gate a
// call in a PreToolUse extension.
type ToolEffect string

const (
	// ToolEffectUnspecified ranks as ToolEffectDestructive, so filters fail closed.
	ToolEffectUnspecified ToolEffect = ""
	// ToolEffectRead observes state and changes nothing.
	ToolEffectRead ToolEffect = "read"
	// ToolEffectWriteLocal changes local, recoverable state such as files in a
	// working directory.
	ToolEffectWriteLocal ToolEffect = "write_local"
	// ToolEffectWriteExternal changes state outside the host, such as a remote
	// API, a message, or a push.
	ToolEffectWriteExternal ToolEffect = "write_external"
	// ToolEffectDestructive deletes or overwrites state that is hard to recover.
	ToolEffectDestructive ToolEffect = "destructive"
)

// rank orders effects by impact, from 1 for ToolEffectRead to 4 for
// ToolEffectDestructive. ToolEffectUnspecified and unknown values rank 4.
func (e ToolEffect) rank() int {
	switch e {
	case ToolEffectRead:
		return rankRead
	case ToolEffectWriteLocal:
		return rankWriteLocal
	case ToolEffectWriteExternal:
		return rankWriteExternal
	default:
		return rankDestructive
	}
}

// The ranks of the effects, by impact.
const (
	rankRead = iota + 1
	rankWriteLocal
	rankWriteExternal
	rankDestructive
)

// Within reports whether e is at or below ceiling.
func (e ToolEffect) Within(ceiling ToolEffect) bool { return e.rank() <= ceiling.rank() }

// Valid reports whether e is ToolEffectUnspecified or one of the named effects.
func (e ToolEffect) Valid() bool {
	switch e {
	case ToolEffectUnspecified, ToolEffectRead, ToolEffectWriteLocal, ToolEffectWriteExternal, ToolEffectDestructive:
		return true
	}
	return false
}

// ToolUse is one call as Execute receives it: where in the Run it is, and the
// Tool's ID and arguments.
type ToolUse struct {
	// SessionID is the Session the call belongs to, for a PreToolUse that asks
	// a person and must know which conversation to ask in.
	SessionID   SessionID  `json:"session_id,omitempty"`
	RunID       RunID      `json:"run_id"`
	Turn        TurnNumber `json:"turn"`
	CallID      ToolCallID `json:"call_id"`
	ToolID      string     `json:"tool_id"`
	Arguments   []byte     `json:"arguments"`
	SourceIndex uint32     `json:"source_index"`
	// Effect is the called tool's ToolSpec.Effect, so a PreToolUse extension
	// can gate the call by impact.
	Effect ToolEffect `json:"effect,omitempty"`
}

// ToolProgressFunc reports a piece of text about a running Tool call. It is
// safe to call from the goroutine that runs Execute.
type ToolProgressFunc func(string)
