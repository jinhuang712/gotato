package wiretest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// geminiWire is one request of the Google Gemini REST API
// (streamGenerateContent with ?alt=sse).
type geminiWire struct {
	geminiRequest

	model string
	sse   bool
}

type geminiRequest struct {
	Tools []struct {
		FunctionDeclarations []struct {
			Name                 string         `json:"name"`
			Parameters           map[string]any `json:"parameters"`
			ParametersJSONSchema map[string]any `json:"parametersJsonSchema"`
		} `json:"functionDeclarations"`
	} `json:"tools"`
	Contents         []geminiContent `json:"contents"`
	GenerationConfig struct {
		MaxOutputTokens int `json:"maxOutputTokens"`
	} `json:"generationConfig"`
}

type geminiContent struct {
	Role  string       `json:"role"`
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Thought          bool                    `json:"thought"`
	Text             string                  `json:"text"`
	ThoughtSignature string                  `json:"thoughtSignature"`
	FunctionCall     *geminiFunctionCall     `json:"functionCall"`
	FunctionResponse *geminiFunctionResponse `json:"functionResponse"`
}

type geminiFunctionCall struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type geminiFunctionResponse struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

func geminiErr(status int, statusName, message string) *apiError {
	return &apiError{
		status: status,
		body: map[string]any{
			"error": map[string]any{
				"code":    status,
				"message": message,
				"status":  statusName,
			},
		},
	}
}

func (*geminiWire) api() string { return APIGemini }

func (*geminiWire) authorize(h http.Header) *apiError {
	if strings.TrimSpace(h.Get("x-goog-api-key")) == "" {
		return geminiErr(http.StatusUnauthorized, "UNAUTHENTICATED", "Method doesn't allow unregistered callers. Please pass an API key in x-goog-api-key.")
	}
	return nil
}

func (*geminiWire) invalid(message string) *apiError {
	return geminiErr(http.StatusBadRequest, "INVALID_ARGUMENT", message)
}

func (*geminiWire) tooManyOutputTokens(asked, limit int) *apiError {
	return geminiErr(http.StatusBadRequest, "INVALID_ARGUMENT",
		fmt.Sprintf("maxOutputTokens (%d) exceeds the model's maximum of %d.", asked, limit))
}

func (*geminiWire) tooLong(tokens, window int) *apiError {
	return geminiErr(http.StatusBadRequest, "INVALID_ARGUMENT",
		fmt.Sprintf("The input token count (%d) exceeds the maximum number of tokens allowed (%d).", tokens, window))
}

func (g *geminiWire) parse(request *Request) (*parsed, *apiError) {
	if err := json.Unmarshal(request.Body, &g.geminiRequest); err != nil {
		return nil, g.invalid("Invalid JSON payload received: " + err.Error())
	}
	if len(g.Contents) == 0 {
		return nil, g.invalid("contents must not be empty.")
	}
	p := &parsed{model: g.model, stream: g.sse, maxOutput: g.GenerationConfig.MaxOutputTokens, tools: g.tools()}
	if e := readGeminiContents(p, g.Contents); e != nil {
		return nil, e
	}
	return p, nil
}

func (g *geminiWire) tools() []toolDef {
	var tools []toolDef
	for _, tool := range g.Tools {
		for _, decl := range tool.FunctionDeclarations {
			schema := decl.ParametersJSONSchema
			if schema == nil {
				schema = decl.Parameters
			}
			tools = append(tools, toolDef{name: decl.Name, schema: schema})
		}
	}
	return tools
}

type geminiPendingCall struct {
	id, name string
}

func readGeminiContents(p *parsed, contents []geminiContent) *apiError {
	var pending []geminiPendingCall
	for i, content := range contents {
		var e *apiError
		switch content.Role {
		case "model":
			if len(pending) > 0 {
				return geminiErr(http.StatusBadRequest, "INVALID_ARGUMENT", "A model turn with functionCall must be followed by a functionResponse turn.")
			}
			pending = collectGeminiCalls(content.Parts)
		case "user", "function", "tool", "":
			pending, e = consumeGeminiUserContent(p, content.Parts, pending)
			if e != nil {
				return e
			}
		default:
			return geminiErr(http.StatusBadRequest, "INVALID_ARGUMENT", fmt.Sprintf("contents[%d].role %q is invalid", i, content.Role))
		}
	}
	if len(pending) > 0 {
		return geminiErr(http.StatusBadRequest, "INVALID_ARGUMENT", fmt.Sprintf("Missing functionResponse for functionCall %q.", pending[0].name))
	}
	return nil
}

func collectGeminiCalls(parts []geminiPart) []geminiPendingCall {
	var pending []geminiPendingCall
	for _, part := range parts {
		if part.FunctionCall != nil {
			pending = append(pending, geminiPendingCall{id: part.FunctionCall.ID, name: part.FunctionCall.Name})
		}
	}
	return pending
}

func consumeGeminiUserContent(p *parsed, parts []geminiPart, pending []geminiPendingCall) ([]geminiPendingCall, *apiError) {
	var e *apiError
	for _, part := range parts {
		if part.FunctionResponse != nil {
			pending, e = matchGeminiResponse(p, part.FunctionResponse, pending)
			if e != nil {
				return nil, e
			}
			continue
		}
		if len(pending) > 0 {
			return nil, geminiErr(http.StatusBadRequest, "INVALID_ARGUMENT", "Please ensure that functionResponse turns answer pending functionCall turns.")
		}
		if part.Text != "" {
			p.events = append(p.events, event{text: part.Text})
		}
	}
	return pending, nil
}

func matchGeminiResponse(p *parsed, fr *geminiFunctionResponse, pending []geminiPendingCall) ([]geminiPendingCall, *apiError) {
	idx := slices.IndexFunc(pending, func(c geminiPendingCall) bool {
		if fr.ID != "" {
			return c.id == fr.ID
		}
		return c.name == fr.Name
	})
	if idx < 0 {
		return nil, geminiErr(http.StatusBadRequest, "INVALID_ARGUMENT", fmt.Sprintf("Unexpected functionResponse for %q with no matching functionCall.", fr.Name))
	}
	pending = slices.Delete(pending, idx, idx+1)
	p.events = append(p.events, event{toolResult: true, text: geminiResponseText(fr.Response)})
	return pending, nil
}

func geminiResponseText(resp map[string]any) string {
	for _, key := range []string{"output", "error", "result"} {
		if s, ok := resp[key].(string); ok {
			return s
		}
	}
	return ""
}

// geminiSig is the signature of a thought or of a call.
func geminiSig(kind, id string) string {
	return "gsig_" + digest("fake-gemini-"+kind+"/"+id, signatureBytes)
}

func (g *geminiWire) validateReasoning() *apiError {
	for _, content := range slices.Backward(g.Contents) {
		if content.Role == "model" {
			if e := checkGeminiModelTurn(content.Parts); e != nil {
				return e
			}
		} else if hasGeminiUserPrompt(content.Parts) {
			return nil
		}
	}
	return nil
}

func hasGeminiUserPrompt(parts []geminiPart) bool {
	for _, part := range parts {
		if part.FunctionResponse == nil && part.Text != "" && !isRuntimeText(part.Text) {
			return true
		}
	}
	return false
}

// signatureProblem is what is wrong with the signature of a thought or of a
// call, or "".
func (part geminiPart) signatureProblem() string {
	if part.Thought && !strings.HasPrefix(part.ThoughtSignature, "gsig_") {
		return "Invalid thoughtSignature on thought part."
	}
	if part.FunctionCall == nil {
		return ""
	}
	if part.ThoughtSignature == "" {
		return "Function call is missing a thoughtSignature in its part."
	}
	if rest, ok := strings.CutPrefix(part.FunctionCall.ID, "gcall_"); ok && part.ThoughtSignature != geminiSig("call", rest) {
		return "Invalid thoughtSignature on functionCall part."
	}
	return ""
}

func checkGeminiModelTurn(parts []geminiPart) *apiError {
	hasCall, hasThought := false, false
	for _, part := range parts {
		if problem := part.signatureProblem(); problem != "" {
			return geminiErr(http.StatusBadRequest, "INVALID_ARGUMENT", problem)
		}
		hasThought = hasThought || part.Thought
		hasCall = hasCall || part.FunctionCall != nil
	}
	if hasCall && !hasThought {
		return geminiErr(http.StatusBadRequest, "INVALID_ARGUMENT", "Model turn with functionCall is missing its required thought part.")
	}
	return nil
}
