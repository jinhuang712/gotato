package wire

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// geminiSyntheticCallIDPrefix marks tool call IDs synthesized when Gemini omits
// functionCall.id, so the encoder omits them when replaying history.
//
// geminiSkipThoughtSignature instructs Gemini to bypass strict thought-signature
// validation when replaying unsigned tool calls (such as cross-model handoffs).
const (
	geminiSyntheticCallIDPrefix = "gemini_call_"
	geminiSkipThoughtSignature  = "skip_thought_signature_validator"
)

// Gemini is the Google Gemini REST wire API (generateContent and
// streamGenerateContent). The zero value is the default.
type Gemini struct{}

// Encode implements API. It writes a GenerateContentRequest body and puts the
// API key in the x-goog-api-key header. It sends Sampling's Temperature,
// MaxTokens (as maxOutputTokens), and ReasoningEffort (as
// thinkingConfig.thinkingLevel with includeThoughts true), and refuses a
// request that sets a reasoning summary. With RoundReasoning the reasoning of an
// earlier Round is left out of the history.
func (Gemini) Encode(call Call) (*Request, error) {
	body, names, err := encodeGeminiRequest(call.Model, call.Request)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	if call.APIKey != "" {
		header.Set("x-goog-api-key", call.APIKey)
	}
	return &Request{
		Body:       body,
		Header:     header,
		NewDecoder: func() Decoder { return newGeminiDecoder(names) },
	}, nil
}

func encodeGeminiRequest(model models.ModelConfig, request models.ModelRequest) ([]byte, map[string]string, error) {
	if err := refuseReasoningSummary("Gemini", request.Sampling); err != nil {
		return nil, nil, err
	}
	names, err := functionNames(request)
	if err != nil {
		return nil, nil, err
	}
	tools, err := geminiTools(request.Tools, names)
	if err != nil {
		return nil, nil, err
	}
	contents, err := geminiContents(model.Facts.RoundReasoning, request.Messages, names)
	if err != nil {
		return nil, nil, err
	}
	payload := geminiRequest{
		Tools:            tools,
		Contents:         contents,
		GenerationConfig: geminiGenConfigOf(request.Sampling),
	}
	if request.SystemInstructions != "" {
		payload.SystemInstruction = &geminiContent{Parts: []geminiPart{{Text: request.SystemInstructions}}}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, fmt.Errorf("model: encode request: %w", err)
	}
	return body, names, nil
}

func geminiGenConfigOf(sampling models.Sampling) *geminiGenConfig {
	var cfg geminiGenConfig
	set := false
	if sampling.Temperature != nil {
		cfg.Temperature = sampling.Temperature
		set = true
	}
	if sampling.MaxTokens != 0 {
		cfg.MaxOutputTokens = sampling.MaxTokens
		set = true
	}
	if sampling.ReasoningEffort != "" {
		cfg.ThinkingConfig = &geminiThinkingConfig{
			IncludeThoughts: true,
			ThinkingLevel:   strings.ToUpper(sampling.ReasoningEffort),
		}
		set = true
	}
	if !set {
		return nil
	}
	return &cfg
}

func geminiTools(specs []models.ToolSpec, names map[string]string) ([]geminiTool, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	decls := make([]geminiFunctionDecl, 0, len(specs))
	for _, spec := range specs {
		name, err := assignFunctionName(names, spec.ID)
		if err != nil {
			return nil, err
		}
		schema, err := toolSchema(spec, `{"type":"object","properties":{}}`)
		if err != nil {
			return nil, err
		}
		decls = append(decls, geminiFunctionDecl{Name: name, Description: spec.Description, ParametersJSONSchema: schema})
	}
	return []geminiTool{{FunctionDeclarations: decls}}, nil
}

func geminiContents(roundReasoning bool, messages []models.Message, names map[string]string) ([]geminiContent, error) {
	start := roundStart(messages)
	callNames := make(map[models.ToolCallID]string)
	contents := make([]geminiContent, 0, len(messages))
	for i, message := range messages {
		role, parts, err := geminiMessageParts(message, names, callNames, keepsReasoning(roundReasoning, i, start))
		if err != nil {
			return nil, err
		}
		if len(parts) > 0 {
			contents = appendGeminiContent(contents, role, parts)
		}
	}
	return contents, nil
}

func appendGeminiContent(contents []geminiContent, role string, parts []geminiPart) []geminiContent {
	if last := len(contents) - 1; last >= 0 && contents[last].Role == role {
		contents[last].Parts = append(contents[last].Parts, parts...)
		return contents
	}
	return append(contents, geminiContent{Role: role, Parts: parts})
}

func geminiMessageParts(message models.Message, names map[string]string, callNames map[models.ToolCallID]string, replay reasoningReplay) (string, []geminiPart, error) {
	switch message.Role {
	case models.RoleUser, models.RoleNotice:
		return "user", geminiUserParts(message), nil
	case models.RoleAssistant:
		parts, err := geminiAssistantParts(message, names, callNames, replay)
		return "model", parts, err
	case models.RoleToolResult:
		return "user", geminiToolResultParts(message, callNames), nil
	default:
		return "", nil, fmt.Errorf("model: unsupported Message role %q", message.Role)
	}
}

func geminiUserParts(message models.Message) []geminiPart {
	var parts []geminiPart
	for _, part := range message.Parts {
		switch part.Kind {
		case models.ContentKindText, models.ContentKindJSON:
			if part.Text != "" {
				parts = append(parts, geminiPart{Text: part.Text})
			}
		case models.ContentKindImage:
			if len(part.Data) > 0 {
				parts = append(parts, geminiPart{InlineData: geminiInlineBlob(part)})
			}
		}
	}
	return parts
}

func geminiAssistantParts(message models.Message, names map[string]string, callNames map[models.ToolCallID]string, replay reasoningReplay) ([]geminiPart, error) {
	var parts []geminiPart
	for _, part := range message.Parts {
		if part.Kind == models.ContentKindReasoning && replay == reasoningDropped {
			continue
		}
		var err error
		if parts, err = appendGeminiAssistantPart(parts, part); err != nil {
			return nil, err
		}
	}
	return appendGeminiToolCalls(parts, message.ToolCalls, names, callNames)
}

func appendGeminiAssistantPart(parts []geminiPart, part models.ContentPart) ([]geminiPart, error) {
	switch part.Kind {
	case models.ContentKindReasoning:
		return appendGeminiThoughtPart(parts, part.Signature), nil
	case models.ContentKindText:
		if part.Text != "" {
			return append(parts, geminiPart{Text: part.Text}), nil
		}
	case models.ContentKindImage, models.ContentKindJSON:
		if len(part.Data) > 0 || part.Text != "" {
			return nil, fmt.Errorf("model: assistant content kind %q is unsupported", part.Kind)
		}
	}
	return parts, nil
}

func appendGeminiThoughtPart(parts []geminiPart, signature []byte) []geminiPart {
	if len(signature) == 0 {
		return parts
	}
	var art geminiThoughtArtifact
	if json.Unmarshal(signature, &art) != nil || !art.GeminiThought {
		return parts
	}
	if art.Thought {
		return append(parts, geminiPart{Thought: true, Text: art.Text, ThoughtSignature: art.ThoughtSignature})
	}
	if art.ThoughtSignature == "" {
		return parts
	}
	if n := len(parts); n > 0 && !parts[n-1].Thought && parts[n-1].FunctionCall == nil && parts[n-1].ThoughtSignature == "" {
		parts[n-1].ThoughtSignature = art.ThoughtSignature
		return parts
	}
	return append(parts, geminiPart{ThoughtSignature: art.ThoughtSignature})
}

func appendGeminiToolCalls(parts []geminiPart, calls []models.ToolCall, names map[string]string, callNames map[models.ToolCallID]string) ([]geminiPart, error) {
	hasSig := anyGeminiCallSignature(calls)
	for i, call := range calls {
		toolID, arguments := call.Written()
		name, err := assignFunctionName(names, toolID)
		if err != nil {
			return nil, err
		}
		callNames[call.ID] = name
		sig := extractGeminiThoughtSignature(call.Signature)
		if !hasSig && i == 0 {
			sig = geminiSkipThoughtSignature
		}
		parts = append(parts, geminiPart{
			FunctionCall: &geminiFunctionCall{
				ID:   geminiCallID(call.ID),
				Name: name,
				Args: json.RawMessage(replayArguments(arguments)),
			},
			ThoughtSignature: sig,
		})
	}
	return parts, nil
}

func anyGeminiCallSignature(calls []models.ToolCall) bool {
	for _, call := range calls {
		if extractGeminiThoughtSignature(call.Signature) != "" {
			return true
		}
	}
	return false
}

func geminiToolResultParts(message models.Message, callNames map[models.ToolCallID]string) []geminiPart {
	var callID models.ToolCallID
	failed := false
	if message.ToolResult != nil {
		callID = message.ToolResult.CallID
		failed = message.ToolResult.Status != "" && message.ToolResult.Status != models.ToolResultStatusOK
	}
	name := callNames[callID]
	if name == "" {
		if callID != "" {
			name = providerFunctionName(string(callID))
		} else {
			name = "unknown_tool"
		}
	}
	respKey := "output"
	if failed {
		respKey = "error"
	}
	resp := &geminiFunctionResponse{
		ID:       geminiCallID(callID),
		Name:     name,
		Response: map[string]any{respKey: toolResultOutput(message)},
	}
	for _, img := range toolResultImages(message) {
		resp.Parts = append(resp.Parts, geminiFunctionRespPart{InlineData: geminiInlineBlob(img)})
	}
	return []geminiPart{{FunctionResponse: resp}}
}

func geminiCallID(id models.ToolCallID) string {
	s := string(id)
	if strings.HasPrefix(s, geminiSyntheticCallIDPrefix) {
		return ""
	}
	return s
}

func extractGeminiThoughtSignature(sig []byte) string {
	if !isJSONObject(sig) {
		return ""
	}
	var wrap geminiCallSignature
	if json.Unmarshal(sig, &wrap) != nil || wrap.Google == nil {
		return ""
	}
	return wrap.Google.ThoughtSignature
}

func geminiInlineBlob(part models.ContentPart) *geminiBlob {
	mimeType := part.MIMEType
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return &geminiBlob{MIMEType: mimeType, Data: base64.StdEncoding.EncodeToString(part.Data)}
}

type geminiRequest struct {
	SystemInstruction *geminiContent   `json:"systemInstruction,omitempty"`
	Tools             []geminiTool     `json:"tools,omitempty"`
	Contents          []geminiContent  `json:"contents"`
	GenerationConfig  *geminiGenConfig `json:"generationConfig,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Thought          bool                    `json:"thought,omitempty"`
	Text             string                  `json:"text,omitempty"`
	InlineData       *geminiBlob             `json:"inlineData,omitempty"`
	FunctionCall     *geminiFunctionCall     `json:"functionCall,omitempty"`
	FunctionResponse *geminiFunctionResponse `json:"functionResponse,omitempty"`
	ThoughtSignature string                  `json:"thoughtSignature,omitempty"`
}

type geminiBlob struct {
	MIMEType string `json:"mimeType"`
	Data     string `json:"data"`
}

type geminiFunctionCall struct {
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type geminiFunctionResponse struct {
	ID       string                   `json:"id,omitempty"`
	Name     string                   `json:"name"`
	Response map[string]any           `json:"response"`
	Parts    []geminiFunctionRespPart `json:"parts,omitempty"`
}

type geminiFunctionRespPart struct {
	InlineData *geminiBlob `json:"inlineData,omitempty"`
}

type geminiTool struct {
	FunctionDeclarations []geminiFunctionDecl `json:"functionDeclarations"`
}

type geminiFunctionDecl struct {
	Name                 string          `json:"name"`
	Description          string          `json:"description,omitempty"`
	ParametersJSONSchema json.RawMessage `json:"parametersJsonSchema"`
}

type geminiGenConfig struct {
	Temperature     *float64              `json:"temperature,omitempty"`
	MaxOutputTokens uint32                `json:"maxOutputTokens,omitempty"`
	ThinkingConfig  *geminiThinkingConfig `json:"thinkingConfig,omitempty"`
}

type geminiThinkingConfig struct {
	IncludeThoughts bool   `json:"includeThoughts,omitempty"`
	ThinkingLevel   string `json:"thinkingLevel,omitempty"`
}

type geminiThoughtArtifact struct {
	GeminiThought    bool   `json:"gemini_thought"`
	Thought          bool   `json:"thought"`
	Text             string `json:"text,omitempty"`
	ThoughtSignature string `json:"thoughtSignature,omitempty"`
}

type geminiCallSignature struct {
	Google *geminiGoogleSignature `json:"google,omitempty"`
}

type geminiGoogleSignature struct {
	ThoughtSignature string `json:"thought_signature,omitempty"`
}

// Gemini implements this Extension, which the compiler checks here.
var _ API = Gemini{}
