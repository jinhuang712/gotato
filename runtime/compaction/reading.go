package compaction

import (
	"math"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// rate is how many tokens the provider counts for one estimated token (bytes
// over 4). 0 means that nothing has told it, and tokens then stay as they are.
type rate float64

// provider converts estimated tokens to the provider's, rounding up.
func (r rate) provider(estimated int) int {
	if estimated <= 0 || r <= 1 {
		return estimated
	}
	return int(math.Ceil(float64(estimated) * float64(r)))
}

// estimated converts a budget in the provider's tokens to estimated ones.
func (r rate) estimated(provider int) int {
	if r <= 1 {
		return provider
	}
	return max(int(float64(provider)/float64(r)), 1)
}

// reading is the Context at one moment, with the rate its counts give. A
// compaction reads it once, before it writes: its Checkpoint clears the counts
// of the Messages it keeps, and with them what the rate is measured from.
type reading struct {
	segments []core.Segment
	tail     []models.Message
	rate     rate
}

// read reads the Context store holds now.
func read(store SegmentStore) reading {
	tail := store.Tail()
	return reading{segments: store.Segments(), tail: tail, rate: rateOf(store, tail)}
}

// again reads the Context after a write to store, at the rate known before it.
func (r reading) again(store SegmentStore) reading {
	return reading{segments: store.Segments(), tail: store.Tail(), rate: r.rate}
}

// messages returns the Messages of the Context: the Segments' and the tail.
func (r reading) messages() []models.Message { return slices.Concat(flatten(r.segments), r.tail) }

// tokens estimates messages, a part of the Context, in the provider's tokens.
func (r reading) tokens(messages []models.Message) int {
	return r.rate.provider(estimateTokens(messages))
}

// segmentTokens estimates the Segments, as a merge sizes them: one at a time.
func (r reading) segmentTokens() int {
	total := 0
	for _, segment := range r.segments {
		total += estimateTokens(segment.Messages)
	}
	return total
}

// flatten returns the rendered Messages of segments, in order.
func flatten(segments []core.Segment) []models.Message {
	var out []models.Message
	for _, segment := range segments {
		out = append(out, segment.Messages...)
	}
	return out
}

// compactionHistory is the optional history a SegmentStore can supply.
type compactionHistory interface {
	Compactions() []core.Compaction
}

// rateOf is the rate the counts in tail give, or else the one the newest
// compaction of store recorded.
func rateOf(store SegmentStore, tail []models.Message) rate {
	if measured := measuredRate(tail); measured > 0 {
		return measured
	}
	if history, ok := store.(compactionHistory); ok {
		for _, c := range slices.Backward(history.Compactions()) {
			if c.TokenRate >= 1 {
				return min(rate(c.TokenRate), text.BytesPerToken)
			}
		}
	}
	return 0
}

// measuredRate is the rate between the first and the last counted reply of
// stretch: what the provider's count grew by, over the estimate of what came
// between, so the tokens a provider adds of its own are left out. It is 0 with
// fewer than two counts.
func measuredRate(stretch []models.Message) rate {
	first, last := -1, -1
	for i, message := range stretch {
		if message.Role == models.RoleAssistant && message.Usage.InputTokens > 0 {
			last = i
			if first < 0 {
				first = i
			}
		}
	}
	if first == last {
		return 0
	}
	grown := float64(stretch[last].Usage.InputTokens) - float64(stretch[first].Usage.InputTokens)
	// A token holds at least a byte.
	return rate(min(max(grown/float64(max(estimateTokens(stretch[first:last]), 1)), 1), text.BytesPerToken))
}
