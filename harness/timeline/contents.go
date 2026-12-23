package timeline

import (
	"slices"
	"strconv"
	"time"

	"github.com/jinhuang712/gotato/core"
)

// Contents is the Context piece by piece: what the last request held, and what
// the last compaction left for the next one. It is never changed once given, so
// that a view tells a change by the pointer.
type Contents struct {
	// Parts are the parts of the last request, nil before the first.
	Parts []core.ContextPart
	// Segments are those in force, oldest first.
	Segments []Segment
	// Checkpoint says that the Context started anew since the last request, by a
	// compaction or by going back, and Retained how many messages it then kept
	// as they were.
	Checkpoint bool
	Retained   int
}

// Segment is what a Client shows of a Segment of the Context.
type Segment struct {
	Number int
	// From and To are when the stretch it closed began and ended.
	From, To time.Time
	Recap    string
	// Tokens is its estimated size, as the last request that held it says once
	// there was one.
	Tokens int
	// Merged are the Segments it stands for, oldest first, when it merged some.
	Merged []MergedSegment
}

// MergedSegment is a Segment that another one stands for, with its own Recap.
type MergedSegment struct {
	core.MergedSegment

	Recap string
}

// Contents returns the Context piece by piece.
func (s *State) Contents() *Contents { return s.contents.now }

// contentsBook follows what the Context holds piece by piece.
type contentsBook struct {
	now *Contents
	// active are the numbers of the Segments in force, oldest first.
	active []int
	// closed is every Segment closed so far, by number. One that was merged or
	// left behind stays, since a merge names it and going back can bring it back.
	closed map[int]Segment
}

func newContentsBook() contentsBook {
	return contentsBook{now: &Contents{}, closed: map[int]Segment{}}
}

// requestBuilt takes the parts of a request. Those that are Segments say what
// the Segments weigh better than the estimate of each did.
func (b *contentsBook) requestBuilt(parts []core.ContextPart) {
	for _, part := range parts {
		if part.Kind != core.ContextPartKindSegment {
			continue
		}
		number, _ := strconv.Atoi(part.Name)
		if segment, ok := b.closed[number]; ok {
			segment.Tokens = part.Tokens
			b.closed[number] = segment
		}
	}
	b.now = &Contents{Parts: parts, Segments: b.segments()}
}

// startFrom takes the Segments and the count of messages that the Context starts
// anew from.
func (b *contentsBook) startFrom(segments []int, messages int) {
	b.active = segments
	b.now = &Contents{Parts: b.now.Parts, Segments: b.segments(), Checkpoint: true, Retained: messages}
}

// segmentClosed keeps a Segment, and reports whether it is one in force: those
// that a fork inherits come after the Event that puts them in force.
func (b *contentsBook) segmentClosed(closed core.Segment) bool {
	bytes := 0
	for _, message := range closed.Messages {
		for _, part := range message.Parts {
			bytes += len(part.Text)
		}
	}
	segment := Segment{Number: closed.Number, From: closed.From, To: closed.To, Recap: closed.Recap, Tokens: EstimateTokens(bytes)}
	for _, merged := range closed.Merged {
		segment.Merged = append(segment.Merged, MergedSegment{MergedSegment: merged})
	}
	b.closed[closed.Number] = segment
	if !slices.Contains(b.active, closed.Number) {
		return false
	}
	now := *b.now
	now.Segments = b.segments()
	b.now = &now
	return true
}

// segments are the Segments in force, each with the Recaps of those it merged.
func (b *contentsBook) segments() []Segment {
	out := make([]Segment, len(b.active))
	for i, number := range b.active {
		segment, ok := b.closed[number]
		if !ok {
			segment.Number = number
		}
		segment.Merged = slices.Clone(segment.Merged)
		for j := range segment.Merged {
			segment.Merged[j].Recap = b.closed[segment.Merged[j].Number].Recap
		}
		out[i] = segment
	}
	return out
}

// bytesPerToken is the size of a token in the estimate that core sizes the parts
// of a request by.
const bytesPerToken = 4

// EstimateTokens is about how many tokens n bytes of text are, where nothing
// counted them.
func EstimateTokens(n int) int {
	// [CONTRACT] it rounds up as core does, so that the size of a Segment stays the same when a request first says it.
	return (n + bytesPerToken - 1) / bytesPerToken
}
