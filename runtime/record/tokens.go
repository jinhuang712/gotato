package record

import (
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// estimateTokens is the bytes the model reads of the Messages, over 4.
// Provider-reported usage lives in the Session's Run records; this estimate
// exists for budgets and inspection.
func estimateTokens(messages []models.Message) int {
	return text.TokensOf(messagesBytes(messages))
}

// partsTotal is the sum of the parts' tokens.
func partsTotal(parts []core.ContextPart) int {
	total := 0
	for _, part := range parts {
		total += part.Tokens
	}
	return total
}
