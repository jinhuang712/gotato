package window

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// messageRole is who a message of the request comes from, as the person reads
// it. A Segment goes to the model as a message of the user.
func messageRole(role models.Role, text string) string {
	switch role {
	case models.RoleUser:
		if strings.HasPrefix(text, "<segment ") || strings.HasPrefix(text, "<segment>") {
			return "Segment"
		}
		return "User"
	case models.RoleAssistant:
		return "Assistant"
	case models.RoleToolResult:
		return "Tool"
	case models.RoleNotice:
		return "System"
	default:
		return "Message"
	}
}

// messageBody is all a message tells the model, as text.
func messageBody(m models.Message) string {
	var lines []string
	result := m.ToolResult
	if result != nil {
		lines = append(lines, fmt.Sprintf("Result %s · %s", result.CallID, result.Status))
	}
	for parts, call := range m.InOrder() {
		for _, p := range parts {
			lines = append(lines, messagePart(p))
		}
		if call != nil {
			lines = append(lines, fmt.Sprintf("Call %s(%s)", call.ToolID, call.Arguments))
		}
	}
	if result != nil && result.SafeError != "" && !slices.Contains(lines, result.SafeError) {
		lines = append(lines, result.SafeError)
	}
	return strings.Join(lines, "\n")
}

func messagePart(p models.ContentPart) string {
	switch p.Kind {
	case models.ContentKindReasoning:
		if p.Text == "" {
			return "[Reasoning artifact]"
		}
		return "Reasoning\n" + p.Text
	case models.ContentKindImage:
		return imageWords(p.MIMEType)
	default:
		return p.Text
	}
}

// imageWords stands for an image, with its type when that is known.
func imageWords(mime string) string {
	if mime != "" {
		return "[Image: " + mime + "]"
	}
	return "[Image]"
}

// messagePreview is the start of a body on one line.
func messagePreview(body string) string {
	n := 0
	for i := range body {
		if n == messagePreviewRunes {
			return strings.Join(strings.Fields(body[:i]), " ") + "…"
		}
		n++
	}
	return strings.Join(strings.Fields(body), " ")
}
