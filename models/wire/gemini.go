package wire

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

const (
	// geminiSyntheticCallIDPrefix begins a call ID made up here, since Gemini
	// may omit functionCall.id. Such an ID is not sent back.
	geminiSyntheticCallIDPrefix = "gemini_call_"
	// geminiSkipThoughtSignature has Gemini take a call it did not sign.
	geminiSkipThoughtSignature = "skip_thought_signature_validator"
	// geminiUnknownTool names the function of a Tool Result whose call is not
	// in the request.
	geminiUnknownTool = "unknown_tool"
)

// Gemini is the Google Gemini REST wire API (generateContent and
// streamGenerateContent). The zero value is the default.
type Gemini struct{}

var _ API = Gemini{}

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

func encodeGeminiRequest(model models.ModelConfig, request models.ModelRequest) ([]byte, wireNames, error) {
	if err := refuseReasoningSummary("Gemini", request.Sampling); err != nil {
		return nil, wireNames{}, err
	}
	// The signature of a text comes after it, as reasoning that nothing follows.
	request, names, err := prepared(request, model.Facts, ownForms{reasoning: isGeminiReasoning, lastReasoning: true, callID: isPlainName})
	if err != nil {
		return nil, wireNames{}, err
	}
	tools, err := geminiTools(request.Tools, names)
	if err != nil {
		return nil, wireNames{}, err
	}
	payload := geminiRequest{
		Tools:            tools,
		Contents:         geminiContents(request.Messages, names),
		GenerationConfig: geminiGenConfigOf(request.Sampling),
	}
	if request.SystemInstructions != "" {
		payload.SystemInstruction = &geminiContent{Parts: []geminiPart{{Text: request.SystemInstructions}}}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, wireNames{}, fmt.Errorf("model: encode request: %w", err)
	}
	return body, names, nil
}

// geminiGenConfigOf is the generation settings a Sampling asks for, or nil when
// it asks for none.
func geminiGenConfigOf(sampling models.Sampling) *geminiGenConfig {
	config := geminiGenConfig{Temperature: sampling.Temperature, MaxOutputTokens: sampling.MaxTokens}
	if sampling.ReasoningEffort != "" {
		config.ThinkingConfig = &geminiThinkingConfig{IncludeThoughts: true, ThinkingLevel: strings.ToUpper(sampling.ReasoningEffort)}
	}
	if config == (geminiGenConfig{}) {
		return nil
	}
	return &config
}

func geminiTools(specs []models.ToolSpec, names wireNames) ([]geminiTool, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	decls := make([]geminiFunctionDecl, 0, len(specs))
	for _, spec := range specs {
		schema, err := toolSchema(spec, `{"type":"object","properties":{}}`)
		if err != nil {
			return nil, err
		}
		decls = append(decls, geminiFunctionDecl{Name: names.of(spec.ID), Description: spec.Description, ParametersJSONSchema: schema})
	}
	return []geminiTool{{FunctionDeclarations: decls}}, nil
}

// geminiContents converts the history into turns, which alternate: what
// follows a turn of the same role joins it.
func geminiContents(messages []models.Message, names wireNames) []geminiContent {
	callNames := make(map[models.ToolCallID]string)
	contents := make([]geminiContent, 0, len(messages))
	for _, message := range messages {
		var turn geminiContent
		switch message.Role {
		case models.RoleAssistant:
			for _, call := range message.ToolCalls {
				callNames[call.ID] = names.of(call.ToolID)
			}
			turn = geminiContent{Role: "model", Parts: geminiReplyParts(message, names)}
		case models.RoleToolResult:
			name := cmp.Or(callNames[message.ToolResult.CallID], geminiUnknownTool)
			turn = geminiContent{Role: "user", Parts: []geminiPart{geminiToolResult(message, name)}}
		default:
			turn = geminiContent{Role: "user", Parts: geminiUserParts(message.Parts)}
		}
		if last := len(contents) - 1; last >= 0 && contents[last].Role == turn.Role {
			contents[last].Parts = append(contents[last].Parts, turn.Parts...)
		} else if len(turn.Parts) > 0 {
			contents = append(contents, turn)
		}
	}
	return contents
}

func geminiUserParts(parts []models.ContentPart) []geminiPart {
	out := make([]geminiPart, 0, len(parts))
	for _, part := range parts {
		if part.Kind == models.ContentKindImage {
			out = append(out, geminiPart{InlineData: geminiInlineData(part)})
		} else {
			out = append(out, geminiPart{Text: part.Text})
		}
	}
	return out
}

// geminiReplyParts is a reply as its Parts in their order, and then its calls,
// also one that the provider wrote between two Parts (models.Message.ToolCalls).
func geminiReplyParts(message models.Message, names wireNames) []geminiPart {
	var parts []geminiPart
	for _, part := range message.Parts {
		if part.Kind == models.ContentKindReasoning {
			parts = appendGeminiThought(parts, part.Signature)
		} else {
			parts = append(parts, geminiPart{Text: part.Text})
		}
	}
	return append(parts, geminiCalls(message.ToolCalls, names)...)
}

// appendGeminiThought adds a thought as it came, or puts the signature of a
// text on the text before it.
func appendGeminiThought(parts []geminiPart, artifact []byte) []geminiPart {
	var thought geminiThoughtArtifact
	if json.Unmarshal(artifact, &thought) != nil {
		return parts
	}
	if thought.Thought {
		return append(parts, geminiPart{Thought: true, Text: thought.Text, ThoughtSignature: thought.ThoughtSignature})
	}
	if thought.ThoughtSignature == "" {
		return parts
	}
	if last := len(parts) - 1; last >= 0 && !parts[last].Thought && parts[last].ThoughtSignature == "" {
		parts[last].ThoughtSignature = thought.ThoughtSignature
		return parts
	}
	return append(parts, geminiPart{ThoughtSignature: thought.ThoughtSignature})
}

// geminiCalls is the calls of a reply. Gemini signs the first of them, and
// refuses calls none of which is signed, as another model's are.
func geminiCalls(calls []models.ToolCall, names wireNames) []geminiPart {
	parts := make([]geminiPart, 0, len(calls))
	signed := false
	for _, call := range calls {
		signature := geminiCallThought(call.Signature)
		signed = signed || signature != ""
		parts = append(parts, geminiPart{
			FunctionCall:     &geminiFunctionCall{ID: geminiCallID(call.ID), Name: names.of(call.ToolID), Args: call.Arguments},
			ThoughtSignature: signature,
		})
	}
	if len(parts) > 0 && !signed {
		parts[0].ThoughtSignature = geminiSkipThoughtSignature
	}
	return parts
}

// geminiToolResult is a Tool Result as the response of the function name.
func geminiToolResult(message models.Message, name string) geminiPart {
	key := "output"
	if resultFailed(message) {
		key = "error"
	}
	response := &geminiFunctionResponse{
		ID:       geminiCallID(message.ToolResult.CallID),
		Name:     name,
		Response: map[string]any{key: resultText(message)},
	}
	for _, image := range imagesOf(message) {
		response.Parts = append(response.Parts, geminiFunctionRespPart{InlineData: geminiInlineData(image)})
	}
	return geminiPart{FunctionResponse: response}
}

// geminiCallID is the ID Gemini gave a call, or empty for one made up here.
func geminiCallID(id models.ToolCallID) string {
	if strings.HasPrefix(string(id), geminiSyntheticCallIDPrefix) {
		return ""
	}
	return string(id)
}

// geminiCallThought is the thought signature in the Signature of a call, or
// empty when it has none.
func geminiCallThought(signature []byte) string {
	var extra geminiCallSignature
	if json.Unmarshal(callExtra(signature), &extra) != nil || extra.Google == nil {
		return ""
	}
	return extra.Google.ThoughtSignature
}

func geminiInlineData(image models.ContentPart) *geminiBlob {
	return &geminiBlob{MIMEType: image.MIMEType, Data: base64.StdEncoding.EncodeToString(image.Data)}
}
