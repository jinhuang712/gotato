package timeline

import (
	"slices"
	"strconv"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// Contents is the Context piece by piece: what the last request held, and what
// the last compaction left for the next one. It is never changed once given, so
// that a view tells a change by the pointer.
type Contents struct {
	// Rate turns another estimate of this Session into the tokens that Parts and
	// Segments are in, the provider's. It is that of the last request counted,
	// which holds through a compaction until the next count.
	Rate TokenRate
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
	// Tokens is its size at Contents.Rate, estimated as the last request that
	// held it says once there was one.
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
	// parts are those of the last request, as estimated.
	parts []core.ContextPart
	// active are the numbers of the Segments in force, oldest first.
	active []int
	// closed is every Segment closed so far, by number, its size as estimated.
	// One that was merged or left behind stays, since a merge names it and going
	// back can bring it back.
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
	b.parts = parts
	rate := b.now.Rate.next()
	b.now = &Contents{Rate: rate, Parts: rate.parts(parts), Segments: b.segments(rate)}
}

// counted takes the rate of the last request, now that the provider counted it.
func (b *contentsBook) counted(rate TokenRate) {
	if rate == b.now.Rate {
		return
	}
	now := *b.now
	now.Rate, now.Parts, now.Segments = rate, rate.parts(b.parts), b.segments(rate)
	b.now = &now
}

// startFrom takes the Segments and the count of messages that the Context starts
// anew from.
func (b *contentsBook) startFrom(segments []int, messages int) {
	b.active = segments
	b.now = &Contents{Rate: b.now.Rate, Parts: b.now.Parts, Segments: b.segments(b.now.Rate), Checkpoint: true, Retained: messages}
}

// segmentClosed keeps a Segment, which may be in force already: those that a fork
// inherits come after the Event that puts them in force.
func (b *contentsBook) segmentClosed(closed core.Segment) {
	bytes := 0
	for _, message := range closed.Messages {
		for _, part := range message.Parts {
			bytes += len(part.Text)
		}
	}
	segment := Segment{Number: closed.Number, From: closed.From, To: closed.To, Recap: closed.Recap, Tokens: contract.EstimateTokens(bytes)}
	for _, merged := range closed.Merged {
		segment.Merged = append(segment.Merged, MergedSegment{MergedSegment: merged})
	}
	b.closed[closed.Number] = segment
	if slices.Contains(b.active, closed.Number) {
		now := *b.now
		now.Segments = b.segments(now.Rate)
		b.now = &now
	}
}

// segments are the Segments in force at rate, each with the Recaps of those it
// merged.
func (b *contentsBook) segments(rate TokenRate) []Segment {
	out := make([]Segment, len(b.active))
	for i, number := range b.active {
		segment, ok := b.closed[number]
		if !ok {
			segment.Number = number
		}
		segment.Tokens = rate.Tokens(segment.Tokens)
		segment.Merged = slices.Clone(segment.Merged)
		for j := range segment.Merged {
			segment.Merged[j].Recap = b.closed[segment.Merged[j].Number].Recap
		}
		out[i] = segment
	}
	return out
}
