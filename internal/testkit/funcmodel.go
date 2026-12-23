package testkit

import (
	"context"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// ModelFunc is a Model that answers each request with the Script the function
// returns for it. An error the function returns fails the call like a
// provider's. It keeps no state and no copy of the requests, so one value
// serves any number of Sessions at once.
type ModelFunc func(context.Context, models.ModelRequest) (Script, error)

// Stream implements models.Model.
func (f ModelFunc) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	script, err := f(ctx, request)
	if err != nil {
		return nil, err
	}
	return &stream{events: script}, nil
}

// Config implements models.Model: no window, no retention and no sampling.
func (ModelFunc) Config() models.ModelConfig { return models.ModelConfig{} }

// FuncModel is a ModelFunc that records every ModelRequest it received. Use it
// when a fixed script order would be racy: several agents sharing one Model,
// or an agent whose inputs arrive in a nondeterministic grouping. The function
// gets a copy of the request, and may block on its context, for example on a
// test gate.
type FuncModel struct {
	noConfig
	requestLog

	answer ModelFunc
}

// NewFuncModel creates a FuncModel.
func NewFuncModel(answer ModelFunc) *FuncModel { return &FuncModel{answer: answer} }

// Stream implements models.Model.
func (m *FuncModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	m.add(request)
	return m.answer.Stream(ctx, cloneRequest(request))
}

// ToolResults returns the text of every tool result in a request, in order:
// the result content, or its safe error when it has none.
func ToolResults(request models.ModelRequest) []string {
	var out []string
	for _, msg := range request.Messages {
		if msg.Role != models.RoleToolResult {
			continue
		}
		out = append(out, ToolResultText(msg))
	}
	return out
}

// ToolResultText returns the text of one tool result Message: its Parts, else
// the result content, else its safe error.
func ToolResultText(msg models.Message) string {
	var b strings.Builder
	for _, p := range msg.Parts {
		b.WriteString(p.Text)
	}
	if b.Len() == 0 && msg.ToolResult != nil {
		for _, p := range msg.ToolResult.Content {
			b.WriteString(p.Text)
		}
		if b.Len() == 0 {
			b.WriteString(msg.ToolResult.SafeError)
		}
	}
	return b.String()
}

// UserText returns the text of every user Message in a request, one per
// line.
func UserText(request models.ModelRequest) string {
	var b strings.Builder
	for _, msg := range request.Messages {
		if msg.Role == models.RoleUser {
			b.WriteString(models.TextOf(msg))
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// PromptText returns the first text part of a Message: the user's prompt.
func PromptText(message models.Message) string {
	for _, part := range message.Parts {
		if part.Kind == models.ContentKindText {
			return part.Text
		}
	}
	return ""
}

// ModelFunc and FuncModel each implement an Extension, which the compiler checks here.
var (
	_ models.Model = ModelFunc(nil)
	_ models.Model = (*FuncModel)(nil)
)
