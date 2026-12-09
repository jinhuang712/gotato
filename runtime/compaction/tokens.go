package compaction

import (
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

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

// tokenRate is how many tokens the provider counts for one estimated token of
// stretch: what its count grew by from the first counted reply to the last,
// over the estimate of what came between, so the tokens a provider adds of its
// own are left out. It is 1 with fewer than two counts, and never below.
func tokenRate(stretch []models.Message) float64 {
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
		return 1
	}
	grown := float64(stretch[last].Usage.InputTokens) - float64(stretch[first].Usage.InputTokens)
	// A token holds at least a byte.
	return min(max(grown/float64(max(estimateTokens(stretch[first:last]), 1)), 1), text.BytesPerToken)
}

// atRate is a budget of tokens in estimated tokens, at the provider's rate.
func atRate(tokens int, rate float64) int {
	if rate <= 1 {
		return tokens
	}
	return max(int(float64(tokens)/rate), 1)
}
