package compaction

import (
	"context"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// TruncateRecap is the deterministic writer for tests and for use without a
// Model: it lists the text of the closed Messages by role and truncates to
// MaxChars (default 2000).
type TruncateRecap struct {
	MaxChars int
}

// Name implements RecapWriter.
func (TruncateRecap) Name() string { return "truncate" }

// WithAgentModel implements RecapWriter: TruncateRecap uses no model.
func (t TruncateRecap) WithAgentModel(models.Model) RecapWriter { return t }

// Validate implements RecapWriter.
func (TruncateRecap) Validate() error { return nil }

// WriteRecap implements RecapWriter.
func (t TruncateRecap) WriteRecap(_ context.Context, request RecapRequest) (models.Message, error) {
	messages := request.Closed
	limit := t.MaxChars
	if limit <= 0 {
		limit = 2000
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Summary of earlier conversation (%d messages):\n", len(messages))
	for _, message := range messages {
		if line := truncateLine(message); line != "" {
			fmt.Fprintf(&b, "- %s: %s\n", message.Role, line)
		}
	}
	text := b.String()
	if len(text) > limit {
		// Cut on a rune boundary: text[:limit] can split a multi-byte rune,
		// and json.Marshal would then turn the invalid bytes into U+FFFD.
		text = cutRunes(text, limit) + "…"
	}
	return models.UserMessage(text), nil
}

// truncateLine is the text TruncateRecap lists for message, or "".
func truncateLine(message models.Message) string {
	line := strings.TrimSpace(models.TextOf(message))
	if line == "" && message.ToolResult != nil {
		line = "[tool " + string(message.ToolResult.Status) + "]"
	}
	if len(message.ToolCalls) > 0 {
		names := make([]string, 0, len(message.ToolCalls))
		for _, call := range message.ToolCalls {
			names = append(names, call.ToolID)
		}
		line = strings.TrimSpace(line + " [called " + strings.Join(names, ", ") + "]")
	}
	return line
}

// TruncateRecap implements this Extension, which the compiler checks here.
var _ RecapWriter = TruncateRecap{}
