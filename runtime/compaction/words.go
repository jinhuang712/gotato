package compaction

import (
	"fmt"
	"time"

	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// readResultInput is the input of read_result.
type readResultInput struct {
	Ref  string `json:"ref" description:"Copy a ref from the conversation, e.g. calls:3.2, result:call_9a2 or msg:m12"`
	Page int    `json:"page,omitempty" description:"Page number, starting at 1"`
}

// readSegmentInput is the input of read_segment.
type readSegmentInput struct {
	Segment int    `json:"segment,omitempty" description:"Original segment number, e.g. 2 within 1-3. Omit with find to search all segments."`
	Find    string `json:"find,omitempty" description:"Case-insensitive text to find. Returns matching lines with refs."`
	Page    int    `json:"page,omitempty" description:"Page number, starting at 1"`
}

// words writes what a text tells the model in the form of its Session: the
// call that reads more, by whether the read tools are declared or stand behind
// call, and the times, in the Session's time zone.
type words struct {
	throughCall bool
	zone        *time.Location
}

// wordsIn returns the words of a Session. A nil zone is UTC.
func wordsIn(zone *time.Location, throughCall bool) words {
	return words{throughCall: throughCall, zone: zoneOf(zone)}
}

// zoneOf is zone, or UTC when it is nil.
func zoneOf(zone *time.Location) *time.Location {
	if zone == nil {
		return time.UTC
	}
	return zone
}

// result writes the call that reads page of what name refs to; 0 names no page.
func (w words) result(name string, page int) string {
	switch {
	case w.throughCall:
		return text.CallThrough(models.CallToolName, ref.ReadResult, readResultInput{Ref: name, Page: page})
	case page == 0:
		return fmt.Sprintf("%s(%q)", ref.ReadResult, name)
	}
	return fmt.Sprintf("%s(ref=%q, page=%d)", ref.ReadResult, name, page)
}

// segment writes the call that reads page of the Segment number; 0 names no
// page.
func (w words) segment(number, page int) string {
	switch {
	case w.throughCall:
		return text.CallThrough(models.CallToolName, ref.ReadSegment, readSegmentInput{Segment: number, Page: page})
	case page == 0:
		return fmt.Sprintf("%s(%d)", ref.ReadSegment, number)
	}
	return fmt.Sprintf("%s(segment=%d, page=%d)", ref.ReadSegment, number, page)
}

// search writes the call that reads the page asked for of a search.
func (w words) search(asked readSegmentInput) string {
	if w.throughCall {
		return text.CallThrough(models.CallToolName, ref.ReadSegment, asked)
	}
	out := fmt.Sprintf("%s(find=%q", ref.ReadSegment, asked.Find)
	if asked.Segment != 0 {
		out += fmt.Sprintf(", segment=%d", asked.Segment)
	}
	if asked.Page != 0 {
		out += fmt.Sprintf(", page=%d", asked.Page)
	}
	return out + ")"
}

// headerAttrs are the attributes of the tag that opens a Segment: the numbers
// it stands for and the times it covers, as far as they are known.
func (w words) headerAttrs(numbers string, from, to time.Time) [][2]string {
	attrs := [][2]string{{"n", numbers}}
	if !from.IsZero() {
		attrs = append(attrs, [2]string{"from", from.In(w.zone).Format(time.RFC3339)})
	}
	if !to.IsZero() {
		attrs = append(attrs, [2]string{"to", to.In(w.zone).Format(time.RFC3339)})
	}
	return attrs
}

// The texts that open a Segment, for read tools that are declared and for ones
// behind call.
const (
	segmentHeader = `Segment %[1]d. %[2]s; reasoning,
intermediate steps, tool calls and their results were left out. read_result(ref) returns
what a ref stands for: calls:%[1]d.1 lists tool calls, each with the ref of its result.
read_segment(%[1]d) returns the segment in full; read_segment(find="text") searches all segments.`
	segmentHeaderThroughCall = `Segment %d. %s; reasoning,
intermediate steps, tool calls and their results were left out. read_result returns what a ref
stands for: %s
lists tool calls, each with the ref of its result.
%s returns the segment in full;
%s searches all segments.`
	mergedHeader = `Merged segments. read_segment(n) returns each of them in full, for n in %s. ` +
		`read_segment(find="text") searches them. read_result(ref) opens a reference.`
	mergedHeaderThroughCall = `Merged segments. %s returns one of them in full, for each segment in %s. %s searches them. %s opens a reference.`
)

// segmentHeader opens the Segment number, of which kept says what stayed.
func (w words) segmentHeader(number int, kept string) string {
	if !w.throughCall {
		return fmt.Sprintf(segmentHeader, number, kept)
	}
	return fmt.Sprintf(segmentHeaderThroughCall, number, kept, w.result(ref.Calls(number, 1).String(), 0), w.segment(number, 0), w.search(readSegmentInput{Find: "text"}))
}

// mergedHeader opens a merged Segment that stands for the Segments of label, of
// which first is the oldest.
func (w words) mergedHeader(first int, label string) string {
	if !w.throughCall {
		return fmt.Sprintf(mergedHeader, label)
	}
	return fmt.Sprintf(mergedHeaderThroughCall, w.segment(first, 0), label, w.search(readSegmentInput{Find: "text"}), w.result(ref.Calls(first, 1).String(), 0))
}
