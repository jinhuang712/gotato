package record

import (
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// estimateTokens is the bytes the model reads of the Messages, over 4.
// Provider-reported usage lives in the Session's Run records; this estimate
// exists for budgets and inspection.
func estimateTokens(messages []models.Message) int {
	return tokensOf(messagesBytes(messages))
}

// contextTokens is the estimate of the request that sends messages with the
// instruction and the tools of request: the sum of its parts.
func contextTokens(messages []models.Message, request models.ModelRequest) int {
	return partsTotal(estimateContext(core.ModelContext{Messages: messages}, request))
}

// tailTokens is n bytes that came after a reply, in tokens at the rate the
// provider counted the request the reply answered: input tokens for sent
// bytes. Each tokenizer packs bytes at its own rate, so the provider's own
// count sizes them better than 4 bytes a token; with no count they are that.
func tailTokens(n, input, sent int) int {
	if input <= 0 || sent <= 0 {
		return tokensOf(n)
	}
	// [LIMITATION] a provider counts tokens of its own beside a request, such as its tool prompt, so a small request's rate runs high; a token holds at least a byte.
	if input >= sent {
		return n
	}
	return (n*input + sent - 1) / sent
}

// partsTotal is the sum of the parts' tokens.
func partsTotal(parts []core.ContextPart) int {
	total := 0
	for _, part := range parts {
		total += part.Tokens
	}
	return total
}

// bytesPerToken is the size of a token in the bytes/4 heuristic.
const bytesPerToken = 4

// tokensOf is the bytes/4 heuristic over n bytes, rounded up.
func tokensOf(n int) int {
	return (n + bytesPerToken - 1) / bytesPerToken
}
