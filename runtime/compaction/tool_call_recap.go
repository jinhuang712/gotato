package compaction

import (
	"encoding/json"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
)

// lineStyle says whether a Segment writes a tool call as a line, and the line.
type lineStyle func(line callLine, loc *time.Location) (string, bool)

// everyLine writes every call as renderLine does, as a Segment with no Recap
// does: nothing else there says what a Run did before its reply.
func everyLine(line callLine, loc *time.Location) (string, bool) {
	return renderLine(line, loc), true
}

// recapLines writes only a call with a tool call recap, by its tool call recap
// and not its arguments, as a Segment with a Recap does: the Recap says the
// rest, and the ref of the group lists every call.
func recapLines(line callLine, loc *time.Location) (string, bool) {
	if line.ToolCallRecap == "" {
		return "", false
	}
	line.Args = ""
	return renderLine(line, loc), true
}

// splitToolCallRecap returns the tool call recap of a call's arguments and the
// arguments without it. Arguments that hold none, one that is not text, or are
// not a JSON object, come back as they are.
func splitToolCallRecap(arguments []byte) (recap string, rest []byte) {
	member, rest, found := text.SplitMember(arguments, core.ToolCallRecapArgument)
	if !found || json.Unmarshal(member, &recap) != nil {
		return "", arguments
	}
	return recap, rest
}
