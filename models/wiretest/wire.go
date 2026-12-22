package wiretest

import (
	"net/http"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/models/internal/text"
)

// apiError is a refusal in a provider's own form.
type apiError struct {
	status int
	body   any
}

// wire is one wire API.
type wire interface {
	api() string
	authorize(h http.Header) *apiError
	// parse decodes the body into the neutral form, refusing what the
	// provider refuses by structure: a malformed tool loop, a missing field.
	parse(g *Server, body []byte, h http.Header) (*parsed, *apiError)
	// invalid wraps a message of the fake's own in the provider's error form.
	invalid(message string) *apiError
	tooManyOutputTokens(p *parsed, limit int) *apiError
	tooLong(tokens, window int) *apiError
	// validateReasoning refuses a request that does not replay the reasoning
	// the provider requires.
	validateReasoning(p *parsed) *apiError
	stream(w *sseWriter, p *parsed, pl *plan, q *quirks)
}

// parsed is a request in a form the four wire APIs share.
type parsed struct {
	model     string
	stream    bool
	maxOutput int
	tools     []toolDef
	events    []event
	midSystem []int
	// store and include are the Responses API's fields of those names.
	store   *bool
	include []string
	header  http.Header
	raw     map[string]any
	// anthropic, chat, responses and gemini hold the typed body, for the wire's
	// own validation: the one of the wire that parsed it is set.
	anthropic *anthropicRequest
	chat      *chatRequest
	responses *responsesRequest
	gemini    *geminiRequest
	body      []byte
}

type toolDef struct {
	name   string
	schema map[string]any
}

// event is one step of the conversation as the model reads it: a text the
// user wrote, or a Tool Result.
type event struct {
	toolResult bool
	text       string
}

// systemTags are the tags Gotato writes into a conversation; a text that
// starts with one is the runtime speaking, not the user.
var systemTags = []string{"<" + text.TagSystem, "<" + text.TagSegment, "<" + text.TagRecap, "<" + text.TagToolCalls}

func isRuntimeText(text string) bool {
	text = strings.TrimSpace(text)
	for _, tag := range systemTags {
		if strings.HasPrefix(text, tag) {
			return true
		}
	}
	return false
}

// lastUser returns the index of the last user text the user wrote.
func (p *parsed) lastUser() int {
	for i, v := range slices.Backward(p.events) {
		if !v.toolResult && !isRuntimeText(v.text) && strings.TrimSpace(v.text) != "" {
			return i
		}
	}
	return -1
}
