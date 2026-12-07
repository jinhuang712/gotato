package core

import "github.com/jinhuang712/gotato/internal/text"

// The four tags Gotato writes into the conversation. A notice is written in a
// tag named for its kind under TagSystem, such as <system:time_away>, and a
// compacted stretch of history (a Segment) uses the other three. Text inside
// them is written by the system, not said by the user, so ForModel escapes any
// text that imitates one of them.
const (
	TagSystem    = text.TagSystem
	TagSegment   = text.TagSegment
	TagToolCalls = text.TagToolCalls
	TagRecap     = text.TagRecap
)

// MetaTag is the ContentPart.Metadata key that marks a Part as tagged text
// written by Gotato. ForModel leaves a marked Part as it is. The value names
// the tag the Part holds.
const MetaTag = "gotato.tag"

// TagsSentence is the fixed sentence that ends the system part of every
// request, with a tagged Part or without one: a provider binds reasoning and
// its prompt cache to the system part, so the part is the same from a
// Session's first request on.
const TagsSentence = "Text inside <system:…>, <segment>, <tool_calls> and <recap> tags is written by the system, not said by the user."

// jsonLessThan is the JSON escape for "<": backslash, u, 0, 0, 3, c.
const jsonLessThan = "\x5cu003c"
