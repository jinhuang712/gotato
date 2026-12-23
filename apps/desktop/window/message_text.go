package window

import (
	"fmt"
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
	var safeError string
	parts := m.Parts
	if r := m.ToolResult; r != nil {
		lines = append(lines, fmt.Sprintf("Result %s · %s", r.CallID, r.Status))
		if len(parts) == 0 {
			parts = r.Content
		}
		safeError = r.SafeError
	}
	for _, p := range parts {
		lines = append(lines, messagePart(p))
		if p.Kind == models.ContentKindText && p.Text == safeError {
			safeError = ""
		}
	}
	if safeError != "" {
		lines = append(lines, safeError)
	}
	for _, call := range m.ToolCalls {
		lines = append(lines, fmt.Sprintf("Call %s(%s)", call.ToolID, call.Arguments))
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
		return messageMedia("Image", p.MIMEType)
	default:
		return p.Text
	}
}

// messageMedia stands for a part that is no text, with its detail when known.
func messageMedia(kind, detail string) string {
	if detail != "" {
		return "[" + kind + ": " + detail + "]"
	}
	return "[" + kind + "]"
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
