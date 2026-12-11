package reftasks

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// lastPrompt returns the text of the last user Message and the tool results
// that follow it.
func lastPrompt(messages []models.Message) (string, []models.ToolResult) {
	var results []models.ToolResult
	for _, message := range slices.Backward(messages) {
		switch message.Role {
		case models.RoleToolResult:
			if message.ToolResult != nil {
				res := *message.ToolResult
				if len(res.Content) == 0 {
					res.Content = message.Parts
				}
				results = append([]models.ToolResult{res}, results...)
			}
		case models.RoleUser:
			return promptText(message), results
		}
	}
	return "", results
}

func resultText(result models.ToolResult) string {
	var b strings.Builder
	for _, part := range result.Content {
		b.WriteString(part.Text)
	}
	return b.String()
}

func containsWord(text, word string) bool {
	return regexp.MustCompile(`\b` + regexp.QuoteMeta(word) + `\b`).MatchString(text)
}

// playScript serves a Script as a Model stream, the way a testkit.FakeModel
// with that one Script does.
func playScript(script testkit.Script) models.ModelStream {
	stream, _ := testkit.NewFakeModel(script).Stream(context.Background(), models.ModelRequest{})
	return stream
}

// promptText returns the first text part of a Message: the user's prompt.
func promptText(message models.Message) string {
	for _, part := range message.Parts {
		if part.Kind == models.ContentKindText {
			return part.Text
		}
	}
	return ""
}
