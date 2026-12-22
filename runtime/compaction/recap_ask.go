package compaction

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// This file words what a ModelRecap asks its model for: the Recap of a stretch,
// and the one Recap of a merge.

// recapModelRequest returns the request that asks for a Recap: the Context of
// request, unchanged, and one user message after it. It is a copy; request is
// not modified. Only the output limit differs from the Context, since a Recap
// needs room; the instruction, tools, Messages, cache hints and key are the
// next call's own, byte for byte.
func recapModelRequest(request RecapRequest, maxTokens uint32) (models.ModelRequest, error) {
	if request.Context == nil {
		return models.ModelRequest{}, ErrNoRecapContext
	}
	out := *request.Context
	out.Messages = make([]models.Message, 0, len(request.Context.Messages)+1)
	for _, message := range request.Context.Messages {
		out.Messages = append(out.Messages, message.Clone())
	}
	out.Messages = append(out.Messages, models.UserMessage(recapAsk(request)))
	if maxTokens == 0 {
		maxTokens = DefaultRecapMaxTokens
	}
	out.Sampling.MaxTokens = maxTokens
	return out, nil
}

// The five headings of a Recap, in the order the message asks for them.
var recapHeadings = []string{"What happened", "Key facts", "Decisions", "Open items", "Where it stands"}

// recapAsk is the message that asks for a Recap (FEATURES.md → F5.1.4). It is a
// request for work, so it carries no tag, and it is never stored.
func recapAsk(request RecapRequest) string {
	loc := request.Location
	if loc == nil {
		loc = time.UTC
	}
	span := "the messages after the last segment"
	if !request.From.IsZero() {
		span += ", from " + request.From.In(loc).Format("2006-01-02 15:04")
	}
	number := "this segment"
	if request.Segment > 0 {
		number = fmt.Sprintf("segment %d", request.Segment)
	}
	return fmt.Sprintf(`%s %s
until now. It closes this stretch of the conversation as %s. The
user's messages stay next to it, and your final replies for a while; your
reasoning, your intermediate steps, the tool calls and their results do not. So
it must say what was done and found without them, for you to go on from it.

%s

Write in the conversation's language, as short bullet points, under these
headings. Leave out a heading that has nothing under it.

%s

Begin What happened with a separate index bullet, five words at most.
Put the distinguishing names, IDs or ranges first, before the shared topic.
%sUse further bullets for details.

Leave out the instructions, the tool list and the environment; they are
sent separately. Do not address the user. Start with the first heading.%s`,
		text.RecapAskPrefix, span, number, recapTextOnly, recapHeadingBlock, topicScope(request), historyBudgetAsk(request.SegmentBudgetTokens))
}

// topicScope anchors the index bullet to the closed stretch. The rest of
// the request still includes the kept tail to retain the cached prefix.
func topicScope(request RecapRequest) string {
	first, last := -1, -1
	for i, m := range request.Closed {
		if m.Role == models.RoleUser {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return ""
	}
	start := visibleOpening(request.Closed[first], request.Context.Messages)
	end := visibleOpening(request.Closed[last], request.Context.Messages)
	if start == "" || end == "" {
		return ""
	}
	return fmt.Sprintf("Scope that bullet only to the closed messages from the user text beginning %q through the one beginning %q, inclusive. Exclude later messages from that bullet.\n", start, end)
}

func visibleOpening(user models.Message, messages []models.Message) string {
	const openingBytes = 48
	body := text.EscapeTags(models.TextOf(user))
	// [SECURITY] a custom ContextBuilder may have removed or redacted the original.
	if body != "" && slices.ContainsFunc(messages, func(m models.Message) bool {
		return m.Role == models.RoleUser && models.TextOf(m) == body
	}) {
		return topicStart(topicText(body), openingBytes)
	}
	return ""
}

// recapTextOnly keeps a model in the middle of its work from going on with it:
// the tools are offered, since the request is the next call's own.
const recapTextOnly = `Reply with text only, whatever your instructions say about tools: no tool runs
now, and a reply that calls one is thrown away. Do not go on with the work and
do not report its state; the next message comes after this recap.`

// recapHeadingBlock is the list of the five headings that every ask for a
// Recap carries.
const recapHeadingBlock = `## What happened     what the user asked for, and what was done
## Key facts         what the tools returned that still matters; copy IDs,
                     numbers, names, times and error codes exactly
## Decisions         what the user or you decided, and why; what was tried and
                     did not work
## Open items        what was promised, asked for, or left unfinished
## Where it stands   only while a task is still running: the step it is on
                     and the next one`

// mergeRecapAsk is the message that asks for the Recap of a merge: one Recap of
// the Recaps of the oldest Segments, under the same rules, and which numbers
// read_segment still reads (specs/compaction.md, a merge). The Recaps
// follow it, each with the times it covers. A Segment that has no Recap
// contributes the digest of its conversation and tool calls instead. When the
// first is a merged Segment, its Recap comes first and is the far past. Like
// recapAsk it is a request for work, so it carries no tag, and it is never
// stored.
func mergeRecapAsk(request MergeRequest) string {
	loc := request.Location
	if loc == nil {
		loc = time.UTC
	}
	label := rangeLabel(request.numbers())
	var b strings.Builder
	fmt.Fprintf(&b, `%[3]s the recaps below. They close the oldest stretch of the
conversation, segments %[1]s, and your recap takes their place. Some user
messages may stay next to it. The originals stay in the record, and
read_segment(n) returns segment n in full, for n in %[1]s.
The recaps may carry refs, such as result:call_9a2 for a tool result or msg:m12
for a message; read_result(ref) returns the original of one. Keep a ref next to
what you state from it, exactly as written, and do not invent one. Your recap
must carry what a later question needs.

Write in the conversation's language, as short bullet points, under these
headings. Leave out a heading that has nothing under it.

%[2]s

Give a brief overview. Preserve decisions and constraints still in force.
Combine repeated updates. For each completed action, state the outcome and
keep the exact names or IDs of the items it changed with that action, even
if a later recap only reports success. Omit unrelated inventory and
superseded plans. In Open items, list only unresolved work.
Do not call tools. Do not address the user. Start with the first heading.
`, label, recapHeadingBlock, text.MergeRecapAskPrefix)
	if len(request.Segments) > 0 && len(request.Segments[0].Merged) > 0 {
		b.WriteString(`
Update the earlier merged recap with the later changes. Return the complete
updated recap. State shared details once. For a series of similar records,
keep each ID with its value in a compact list. State each outcome once.
`)
	}
	for _, segment := range request.Segments {
		name, recap := mergeRecapOf(segment, loc)
		fmt.Fprintf(&b, "\n--- recap of %s ---\n%s\n--- end ---\n", name, recap)
	}
	return b.String()
}

// mergeRecapModelRequest returns the request that asks for the Recap of a
// merge: one user message, the ask with the Recaps of the Segments merged
// below it, and the Session's cache key. It holds no instruction, tools or
// earlier Messages, so it stays small and cannot be refused as too long when
// the Context was.
func mergeRecapModelRequest(request MergeRequest, maxTokens uint32) models.ModelRequest {
	if maxTokens == 0 {
		maxTokens = DefaultRecapMaxTokens
	}
	return models.ModelRequest{
		Messages: []models.Message{models.UserMessage(mergeRecapAsk(request))},
		Sampling: models.Sampling{MaxTokens: maxTokens},
		CacheKey: request.CacheKey,
	}
}

// numbers returns the numbers of the Segments the merge stands for, oldest
// first, which read_segment reads once it is merged.
func (r MergeRequest) numbers() []int { return numbersOf(r.Segments) }
