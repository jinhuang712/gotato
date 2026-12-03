package core

// ContextPart is one part of a request, and the tokens it is estimated to
// weigh. A part gathers every piece of one Kind and one Name, in the order the
// request first holds them.
type ContextPart struct {
	Kind ContextPartKind `json:"kind"`
	// Name tells apart the parts of one Kind: the tag of a ContextBlock, a
	// Tool's ID or its ToolSet's name, a Segment's number, the Tool a call or
	// a result belongs to. It is empty for the instruction's own text and for
	// the Kinds that have one part.
	Name   string `json:"name,omitempty"`
	Tokens int    `json:"tokens"`
}

// ContextPartKind says what a part of a request holds.
type ContextPartKind string

const (
	// ContextPartKindInstruction is the instruction: its text, with the
	// sentence Gotato adds about its tags, and each tagged ContextBlock, named
	// by its tag.
	ContextPartKindInstruction ContextPartKind = "instruction"
	// ContextPartKindTools is the definitions of the Tools: a Tool of the
	// Agent's own named by its ID, and every Tool of a ToolSet under the
	// ToolSet's name.
	ContextPartKindTools ContextPartKind = "tools"
	// ContextPartKindSegment is a Segment with its Recap, named by its number.
	ContextPartKindSegment ContextPartKind = "segment"
	// ContextPartKindUser is the user's messages.
	ContextPartKindUser ContextPartKind = "user"
	// ContextPartKindNotice is the notices.
	ContextPartKindNotice ContextPartKind = "notice"
	// ContextPartKindReply is the text of the model's replies.
	ContextPartKindReply ContextPartKind = "reply"
	// ContextPartKindReasoning is the reasoning of the model's replies.
	ContextPartKindReasoning ContextPartKind = "reasoning"
	// ContextPartKindToolCall is the arguments of the Tool calls, by Tool.
	ContextPartKindToolCall ContextPartKind = "tool_call"
	// ContextPartKindToolResult is the Tool Results, by Tool.
	ContextPartKindToolResult ContextPartKind = "tool_result"
)

// ContextGroup says what a compaction can do to a part of a request.
type ContextGroup string

const (
	// ContextGroupFixed is a part no compaction shortens.
	ContextGroupFixed ContextGroup = "fixed"
	// ContextGroupMergeable is a part a merge of the oldest Segments shortens.
	ContextGroupMergeable ContextGroup = "mergeable"
	// ContextGroupClosable is a part a compaction closes into a Segment: what
	// came since the last Checkpoint.
	ContextGroupClosable ContextGroup = "closable"
)

// Group is what a compaction can do to a part of the Kind.
func (k ContextPartKind) Group() ContextGroup {
	switch k {
	case ContextPartKindInstruction, ContextPartKindTools:
		return ContextGroupFixed
	case ContextPartKindSegment:
		return ContextGroupMergeable
	}
	return ContextGroupClosable
}
