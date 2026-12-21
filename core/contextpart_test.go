package core

import "testing"

// TestEachPartKindHasTheGroupACompactionGivesIt: the instruction and the tools
// are fixed, a Segment is mergeable, and every part since the last Checkpoint
// is closable.
func TestEachPartKindHasTheGroupACompactionGivesIt(t *testing.T) {
	t.Parallel()
	groups := map[ContextPartKind]ContextGroup{
		ContextPartKindInstruction: ContextGroupFixed,
		ContextPartKindTools:       ContextGroupFixed,
		ContextPartKindSegment:     ContextGroupMergeable,
		ContextPartKindUser:        ContextGroupClosable,
		ContextPartKindNotice:      ContextGroupClosable,
		ContextPartKindReply:       ContextGroupClosable,
		ContextPartKindReasoning:   ContextGroupClosable,
		ContextPartKindToolCall:    ContextGroupClosable,
		ContextPartKindToolResult:  ContextGroupClosable,
	}
	for kind, group := range groups {
		if kind.Group() != group {
			t.Errorf("%s is in %s, want %s", kind, kind.Group(), group)
		}
	}
}
