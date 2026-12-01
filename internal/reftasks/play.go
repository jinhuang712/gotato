package reftasks

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/testkit"
)

// lastPrompt returns the text of the last user Message and the tool results
// that follow it.
func lastPrompt(messages []core.Message) (string, []core.ToolResult) {
	var results []core.ToolResult
	for _, message := range slices.Backward(messages) {
		switch message.Role {
		case core.RoleToolResult:
			if message.ToolResult != nil {
				results = append([]core.ToolResult{*message.ToolResult}, results...)
			}
		case core.RoleUser:
			return promptText(message), results
		}
	}
	return "", results
}

func resultText(result core.ToolResult) string {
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
func playScript(script testkit.Script) core.ModelStream {
	stream, _ := testkit.NewFakeModel(script).Stream(context.Background(), core.ModelRequest{})
	return stream
}

// promptText returns the first text part of a Message: the user's prompt.
func promptText(message core.Message) string {
	for _, part := range message.Parts {
		if part.Kind == core.ContentKindText {
			return part.Text
		}
	}
	return ""
}
