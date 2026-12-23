package compaction

import (
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// size is the size of the Context r in the provider's tokens, sent with the
// instruction and the tools of request: the input and output tokens the last
// model call reported, plus what came after it at the rate of that count
// (tokensAfter). With no reported usage it is an estimate.
func (r reading) size(request models.ModelRequest) int {
	messages := r.messages()
	for i, message := range slices.Backward(messages) {
		usage := message.Usage
		if message.Role == models.RoleAssistant && usage.InputTokens+usage.OutputTokens > 0 {
			sent := requestBytes(request) + messagesBytes(messages[:i])
			return int(usage.InputTokens+usage.OutputTokens) + tokensAfter(messagesBytes(messages[i+1:]), int(usage.InputTokens), sent)
		}
	}
	return r.estimate(request)
}

// estimate is the size of the Context r without what a model call reported:
// the sum of the estimates of the request's parts, at the rate of r.
func (r reading) estimate(request models.ModelRequest) int {
	total := 0
	for _, part := range estimateContext(core.ModelContext{Messages: r.messages()}, request) {
		total += part.Tokens
	}
	return r.rate.provider(total)
}

// tokensAfter is n bytes that came after a reply, in tokens at the rate the
// provider counted the request the reply answered: input tokens for sent
// bytes. Each tokenizer packs bytes at its own rate, so the provider's own
// count sizes them better than 4 bytes a token; with no count they are that.
func tokensAfter(n, input, sent int) int {
	if input <= 0 || sent <= 0 {
		return text.TokensOf(n)
	}
	// [LIMITATION] a provider counts tokens of its own beside a request, such as its tool prompt, so a small request's rate runs high; a token holds at least a byte.
	if input >= sent {
		return n
	}
	return (n*input + sent - 1) / sent
}
