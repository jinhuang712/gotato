package compaction

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// checkSegment is what the frame requires of a Segment a Builder returned,
// before it stamps and writes it: the Messages are plain user and assistant
// Messages; a tagged Part is well formed and holds no tag of its own, so
// nothing in it can end its tag early and speak as the system; and every ref in
// the shapes CodeSegments writes names a Message or a Tool call among the closed
// Messages, so it stays readable.
func checkSegment(built core.Segment, closed []models.Message) error {
	if len(built.Messages) == 0 {
		return fmt.Errorf("%w: the Segment has no Messages", ErrBadPart)
	}
	for i, message := range built.Messages {
		if err := checkSegmentMessage(i, message); err != nil {
			return err
		}
	}
	return checkRefs(built, closed)
}

// checkSegmentMessage is what checkSegment requires of Message i of a Segment.
func checkSegmentMessage(i int, message models.Message) error {
	switch {
	case message.Role != models.RoleUser && message.Role != models.RoleAssistant:
		return fmt.Errorf("%w: Message %d of the Segment has role %q, not user or assistant", ErrBadPart, i+1, message.Role)
	case len(message.ToolCalls) > 0 || message.ToolResult != nil || message.Notice != nil:
		return fmt.Errorf("%w: Message %d of the Segment holds a tool call, a tool result or a notice", ErrBadPart, i+1)
	}
	for _, part := range message.Parts {
		if tag, tagged := part.Metadata[core.MetaTag]; tagged {
			if err := checkTagged(tag, part); err != nil {
				return fmt.Errorf("%w: Message %d: %w", ErrBadPart, i+1, err)
			}
		}
	}
	return nil
}

// checkTagged requires a Part marked MetaTag to be one of Gotato's four tags,
// open and close, around text that holds no tag start or end: ForModel leaves
// such a Part as it is, so that text is the only guard.
func checkTagged(tag string, part models.ContentPart) error {
	if !text.IsTag(tag) {
		return fmt.Errorf("a tagged Part names the tag %q, which is none of the four", tag)
	}
	if tag == core.TagSystem {
		// A notice's tag is named for its kind, system:kind.
		tag = noticeTagOf(part.Text)
	}
	closing := "</" + tag + ">"
	// The name ends where the text of the tag or its first attribute starts:
	// <recapture> opens no <recap>.
	attrs, opened := strings.CutPrefix(part.Text, "<"+tag)
	opened = opened && (strings.HasPrefix(attrs, ">") || strings.HasPrefix(attrs, " "))
	if part.Kind != models.ContentKindText || !opened || !strings.HasSuffix(part.Text, closing) {
		return fmt.Errorf("a tagged Part is not text of the form <%s ...>...%s", tag, closing)
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(part.Text, "<"), closing)
	if text.EscapeTags(inner) != inner {
		return fmt.Errorf("the text of a <%s> Part holds a tag", tag)
	}
	return nil
}

// noticeTagOf returns the name of the tag that opens s when it is a notice's,
// system:kind with a kind that is a tag name, and core.TagSystem otherwise.
func noticeTagOf(s string) string {
	name, _, found := strings.Cut(strings.TrimPrefix(s, "<"), ">")
	kind, isNotice := strings.CutPrefix(name, core.TagSystem+":")
	if !found || !isNotice || !text.IsTagName(kind) {
		return core.TagSystem
	}
	return name
}

// checkRefs requires each ref the Segment's own parts carry to name something
// the Segment closed: a user or assistant Message by its ID, a Tool call by
// the ID of its call or of its result, a group of calls by its place.
func checkRefs(built core.Segment, closed []models.Message) error {
	if err := checkCallsRefs(built, len(callGroups(closed))); err != nil {
		return err
	}
	messages, calls := map[string]bool{}, map[string]bool{}
	for _, message := range closed {
		if message.ToolResult != nil {
			calls[string(message.ToolResult.CallID)] = true
			continue
		}
		messages[string(message.ID)] = true
		for _, call := range message.ToolCalls {
			calls[string(call.ID)] = true
		}
	}
	carried := refsOf(built)
	for _, name := range slices.Concat(carried.messages, carried.results) {
		if !knownRef(name, messages, calls) {
			return fmt.Errorf("%w: the Segment carries the ref %s, which names nothing it closed", ErrBadPart, name)
		}
	}
	return nil
}

// checkCallsRefs requires each ref of a group of tool calls to name one of the
// groups the Segment closed.
func checkCallsRefs(built core.Segment, groups int) error {
	for _, name := range refsOf(built).calls {
		parsed, _ := ref.Parse(name)
		if number, group, ok := parsed.Group(); !ok || number != built.Number || group < 1 || group > groups {
			return fmt.Errorf("%w: the Segment carries the ref %s, which names none of its tool calls", ErrBadPart, name)
		}
	}
	return nil
}

// knownRef says the ref name names a Message among messages or a Tool call
// among calls.
func knownRef(name string, messages, calls map[string]bool) bool {
	parsed, ok := ref.Parse(name)
	return ok && (parsed.Kind == ref.KindMessage && messages[parsed.ID] || parsed.Kind == ref.KindResult && calls[parsed.ID])
}
