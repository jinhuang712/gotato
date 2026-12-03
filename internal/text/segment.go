package text

import (
	"strconv"
	"strings"
)

// segmentIDPrefix starts the ID of every Message a Segment renders.
const segmentIDPrefix = "segment-"

// SegmentMessageID is the ID of the i-th Message, from 1, that Segment number
// renders. The Record gives it to each of them, and the estimate of a request
// reads the Segment back from it (SegmentOfMessage).
func SegmentMessageID(number, i int) string {
	return segmentIDPrefix + strconv.Itoa(number) + "-" + strconv.Itoa(i)
}

// SegmentOfMessage returns the number of the Segment that rendered the Message
// with the ID, as text, and false for the ID of any other Message.
func SegmentOfMessage(id string) (string, bool) {
	rest, ok := strings.CutPrefix(id, segmentIDPrefix)
	if !ok {
		return "", false
	}
	number, _, ok := strings.Cut(rest, "-")
	return number, ok && number != ""
}
