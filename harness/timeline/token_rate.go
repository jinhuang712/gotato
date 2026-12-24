package timeline

import (
	"math"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// TokenRate is how many tokens the provider counted for one estimated token,
// over a whole request. Each tokenizer packs bytes at its own rate, so the
// estimates tell how a request divides and the count tells its size: whatever a
// person or a rule compares with a context window goes through Tokens first.
// Zero means that nothing was counted yet.
//
// The runtime measures another rate for a compaction, from what the count grew
// by between two replies. That sizes what is added to a request; this one sizes
// the request with what the provider adds of its own, so that it is the count.
type TokenRate float64

// TokenRateOf is the rate of a request of counted input tokens and estimated
// ones, or zero when either is not known.
func TokenRateOf(counted uint64, estimated int) TokenRate {
	if estimated <= 0 {
		return 0
	}
	return TokenRate(float64(counted) / float64(estimated))
}

// Tokens is estimated tokens in the provider's. With nothing counted yet they
// stay the estimate.
func (r TokenRate) Tokens(estimated int) int {
	if r <= 0 {
		return estimated
	}
	return int(math.Round(float64(estimated) * float64(r)))
}

// next is the rate for the request after the one that was counted, until it is
// counted too.
func (r TokenRate) next() TokenRate {
	// A token holds at least a byte. Past that, the count was mostly what the provider adds of its own to a small request, which does not grow with it.
	return min(r, contract.BytesPerToken)
}

// parts are the estimated parts of a request in the provider's tokens.
func (r TokenRate) parts(estimated []core.ContextPart) []core.ContextPart {
	out := slices.Clone(estimated)
	for i := range out {
		out[i].Tokens = r.Tokens(out[i].Tokens)
	}
	return out
}
