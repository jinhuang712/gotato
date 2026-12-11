package compaction

import (
	"math"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// compactionHistory is the optional history a SegmentStore can supply.
type compactionHistory interface {
	Compactions() []core.Compaction
}

// contextTokens is the estimate of the request that sends messages with the
// instruction and the tools of request: the sum of its parts.
func contextTokens(messages []models.Message, request models.ModelRequest) int {
	total := 0
	for _, part := range estimateContext(core.ModelContext{Messages: messages}, request) {
		total += part.Tokens
	}
	return total
}

// tailTokens is n bytes that came after a reply, in tokens at the rate the
// provider counted the request the reply answered: input tokens for sent
// bytes. Each tokenizer packs bytes at its own rate, so the provider's own
// count sizes them better than 4 bytes a token; with no count they are that.
func tailTokens(n, input, sent int) int {
	if input <= 0 || sent <= 0 {
		return text.TokensOf(n)
	}
	// [LIMITATION] a provider counts tokens of its own beside a request, such as its tool prompt, so a small request's rate runs high; a token holds at least a byte.
	if input >= sent {
		return n
	}
	return (n*input + sent - 1) / sent
}

// measuredTokenRate is how many tokens the provider counts for one estimated token of
// stretch: what its count grew by from the first counted reply to the last,
// over the estimate of what came between, so the tokens a provider adds of its
// own are left out. It returns (1, false) with fewer than two counts.
func measuredTokenRate(stretch []models.Message) (float64, bool) {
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
		return 1, false
	}
	grown := float64(stretch[last].Usage.InputTokens) - float64(stretch[first].Usage.InputTokens)
	// A token holds at least a byte.
	return min(max(grown/float64(max(estimateTokens(stretch[first:last]), 1)), 1), text.BytesPerToken), true
}

func tokenRate(stretch []models.Message) float64 {
	rate, _ := measuredTokenRate(stretch)
	return rate
}

// lastTokenRate reads the newest known rate from the compaction history.
func lastTokenRate(store SegmentStore) (float64, bool) {
	if history, ok := store.(compactionHistory); ok {
		for _, c := range slices.Backward(history.Compactions()) {
			if c.TokenRate >= 1 {
				return min(c.TokenRate, text.BytesPerToken), true
			}
		}
	}
	return 1, false
}

// knownTokenRate prefers a measurement from stretch to a saved rate.
func knownTokenRate(store SegmentStore, stretch []models.Message) (float64, bool) {
	if rate, ok := measuredTokenRate(stretch); ok {
		return rate, true
	}
	return lastTokenRate(store)
}

func tokenRateFor(store SegmentStore, stretch []models.Message) float64 {
	rate, _ := knownTokenRate(store, stretch)
	return rate
}

// savedTokenRate returns the measured or saved provider token rate when known,
// or 0 when unmeasured so callers can set Compaction.TokenRate without branching.
func savedTokenRate(store SegmentStore, stretch []models.Message) float64 {
	if rate, rated := knownTokenRate(store, stretch); rated {
		return rate
	}
	return 0
}

// scaleTokens converts estimated tokens to provider tokens, rounding up.
func scaleTokens(tokens int, rate float64) int {
	if tokens <= 0 || rate <= 1 {
		return tokens
	}
	return int(math.Ceil(float64(tokens) * rate))
}

// atRate is a budget of tokens in estimated tokens, at the provider's rate.
func atRate(tokens int, rate float64) int {
	if rate <= 1 {
		return tokens
	}
	return max(int(float64(tokens)/rate), 1)
}
