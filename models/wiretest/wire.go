package wiretest

import (
	"net/http"
	"slices"
	"strings"
)

// apiError is a refusal in a provider's own form.
type apiError struct {
	status int
	body   any
}

// wire is one wire API, for one request: it reads the request, and writes the
// reply to it.
type wire interface {
	api() string
	authorize(h http.Header) *apiError
	// parse decodes the request into the neutral form, refusing what the
	// provider refuses by structure: a malformed tool loop, a missing field. It
	// keeps what only its own checks and its reply need.
	parse(request *Request) (*parsed, *apiError)
	// invalid wraps a message of the fake's own in the provider's error form.
	invalid(message string) *apiError
	tooManyOutputTokens(asked, limit int) *apiError
	tooLong(tokens, window int) *apiError
	// validateReasoning refuses a request that does not replay the reasoning
	// the provider requires.
	validateReasoning() *apiError
	stream(x *exchange, reply plan)
}

// parsed is a request in a form the four wire APIs share.
type parsed struct {
	model     string
	stream    bool
	maxOutput int
	tools     []toolDef
	events    []event
	midSystem []int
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

// systemTags open the tags Gotato writes into a conversation, as the runtime
// names them; a text that starts with one is the runtime speaking, not the
// user.
var systemTags = []string{"<system", "<segment", "<recap", "<tool_calls"}

func isRuntimeText(text string) bool {
	text = strings.TrimSpace(text)
	return slices.ContainsFunc(systemTags, func(tag string) bool { return strings.HasPrefix(text, tag) })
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
