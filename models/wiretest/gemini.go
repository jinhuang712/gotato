package wiretest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// Google Gemini REST API (streamGenerateContent with ?alt=sse).
type geminiWire struct {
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
	GenerationConfig *struct {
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

func (geminiWire) api() string { return APIGemini }

func (geminiWire) authorize(h http.Header) *apiError {
	if strings.TrimSpace(h.Get("x-goog-api-key")) == "" {
		return geminiErr(http.StatusUnauthorized, "UNAUTHENTICATED", "Method doesn't allow unregistered callers. Please pass an API key in x-goog-api-key.")
	}
	return nil
}

func (geminiWire) invalid(message string) *apiError {
	return geminiErr(http.StatusBadRequest, "INVALID_ARGUMENT", message)
}

func (geminiWire) tooManyOutputTokens(p *parsed, limit int) *apiError {
	return geminiErr(http.StatusBadRequest, "INVALID_ARGUMENT",
		fmt.Sprintf("maxOutputTokens (%d) exceeds the model's maximum of %d.", p.maxOutput, limit))
}

func (geminiWire) tooLong(tokens, window int) *apiError {
	return geminiErr(http.StatusBadRequest, "INVALID_ARGUMENT",
		fmt.Sprintf("The input token count (%d) exceeds the maximum number of tokens allowed (%d).", tokens, window))
}

func (g geminiWire) parse(_ *Server, body []byte, h http.Header) (*parsed, *apiError) {
	var req geminiRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, g.invalid("Invalid JSON payload received: " + err.Error())
	}
	var raw map[string]any
	_ = json.Unmarshal(body, &raw)
	if len(req.Contents) == 0 {
		return nil, g.invalid("contents must not be empty.")
	}
	maxOut := 0
	if req.GenerationConfig != nil {
		maxOut = req.GenerationConfig.MaxOutputTokens
	}
	p := &parsed{model: g.model, stream: g.sse, maxOutput: maxOut, header: h, raw: raw, gemini: &req, body: body}
	readGeminiTools(p, &req)
	if e := readGeminiContents(p, req.Contents); e != nil {
		return nil, e
	}
	return p, nil
}

func readGeminiTools(p *parsed, req *geminiRequest) {
	for _, tool := range req.Tools {
		for _, decl := range tool.FunctionDeclarations {
			schema := decl.ParametersJSONSchema
			if schema == nil {
				schema = decl.Parameters
			}
			p.tools = append(p.tools, toolDef{name: decl.Name, schema: schema})
		}
	}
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
	idx := -1
	for i, c := range pending {
		if (fr.ID != "" && c.id == fr.ID) || (fr.ID == "" && c.name == fr.Name) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, geminiErr(http.StatusBadRequest, "INVALID_ARGUMENT", fmt.Sprintf("Unexpected functionResponse for %q with no matching functionCall.", fr.Name))
	}
	pending = append(pending[:idx], pending[idx+1:]...)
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

func geminiSig(kind, id string) string {
	sum := sha256.Sum256([]byte("fake-gemini-" + kind + "/" + id))
	return "gsig_" + hex.EncodeToString(sum[:12])
}

func (geminiWire) validateReasoning(p *parsed) *apiError {
	contents := p.gemini.Contents
	lastUser := -1
	for i, c := range contents {
		if (c.Role == "user" || c.Role == "") && hasGeminiUserPrompt(c.Parts) {
			lastUser = i
		}
	}
	for i := lastUser + 1; i < len(contents); i++ {
		if contents[i].Role != "model" {
			continue
		}
		if e := checkGeminiModelTurn(contents[i].Parts); e != nil {
			return e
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

func (geminiWire) stream(s *sseWriter, p *parsed, pl *plan, _ *quirks) {
	g := &geminiStream{s: s, p: p, pl: pl}
	g.writeThought()
	if !g.writeContent() {
		return
	}
	g.writeFinish()
}

type geminiStream struct {
	s  *sseWriter
	p  *parsed
	pl *plan
}

func (g *geminiStream) chunk(parts []any, finish string, usage map[string]any) {
	candidate := map[string]any{
		"index":   0,
		"content": map[string]any{"role": "model", "parts": parts},
	}
	if finish != "" {
		candidate["finishReason"] = finish
	}
	payload := map[string]any{
		"candidates":   []any{candidate},
		"modelVersion": g.p.model,
	}
	if usage != nil {
		payload["usageMetadata"] = usage
	}
	g.s.event("", payload)
}

func (g *geminiStream) writeThought() {
	if g.pl.reasoning == "" {
		return
	}
	thoughtChunks := chunks(g.pl.reasoning, reasoningChunkBytes)
	for i, chunk := range thoughtChunks {
		part := map[string]any{"thought": true, "text": chunk}
		if i == len(thoughtChunks)-1 {
			part["thoughtSignature"] = geminiSig("thought", g.pl.id)
		}
		g.chunk([]any{part}, "", nil)
	}
}

func (g *geminiStream) writeContent() bool {
	pl := g.pl
	if pl.call == nil {
		return pl.play(g.s, textChunks, pl.text, func(t string) {
			g.chunk([]any{map[string]any{"text": t}}, "", nil)
		}, g.overflow)
	}
	var args map[string]any
	_ = json.Unmarshal([]byte(pl.call.args), &args)
	if args == nil {
		args = map[string]any{}
	}
	part := map[string]any{
		"functionCall": map[string]any{
			"id":   "gcall_" + pl.id,
			"name": pl.call.name,
			"args": args,
		},
	}
	if pl.reasoning != "" {
		part["thoughtSignature"] = geminiSig("call", pl.id)
	}
	sent := false
	return pl.play(g.s, argsChunks, pl.call.args, func(string) {
		if !sent {
			sent = true
			g.chunk([]any{map[string]any{"text": ""}}, "", nil)
		}
	}, g.overflowAfterCall(part))
}

func (g *geminiStream) overflowAfterCall(part map[string]any) func(string) {
	return func(string) {
		g.chunk([]any{part}, "", nil)
		g.overflow("")
	}
}

func (g *geminiStream) overflow(string) {
	g.s.event("", map[string]any{
		"error": map[string]any{
			"code":    400,
			"message": "The input token count exceeds the maximum number of tokens allowed.",
			"status":  "INVALID_ARGUMENT",
		},
	})
}

func (g *geminiStream) writeFinish() {
	pl := g.pl
	if pl.call != nil {
		var args map[string]any
		_ = json.Unmarshal([]byte(pl.call.args), &args)
		if args == nil {
			args = map[string]any{}
		}
		part := map[string]any{
			"functionCall": map[string]any{
				"id":   "gcall_" + pl.id,
				"name": pl.call.name,
				"args": args,
			},
		}
		if pl.reasoning != "" {
			part["thoughtSignature"] = geminiSig("call", pl.id)
		}
		g.chunk([]any{part}, "STOP", g.usage())
		return
	}
	g.chunk([]any{}, "STOP", g.usage())
}

func (g *geminiStream) usage() map[string]any {
	pl := g.pl
	thoughts := len(pl.reasoning) / bytesPerToken
	return map[string]any{
		"promptTokenCount":        pl.input,
		"cachedContentTokenCount": pl.cached,
		"candidatesTokenCount":    pl.output,
		"thoughtsTokenCount":      thoughts,
		"totalTokenCount":         pl.input + pl.output + thoughts,
	}
}
