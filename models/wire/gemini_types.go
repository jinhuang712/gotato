package wire

import (
	"encoding/json"
)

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

type geminiResponseChunk struct {
	Candidates     []geminiCandidate     `json:"candidates"`
	UsageMetadata  *geminiUsageMetadata  `json:"usageMetadata"`
	ModelVersion   string                `json:"modelVersion"`
	PromptFeedback *geminiPromptFeedback `json:"promptFeedback"`
	Error          *geminiStreamError    `json:"error"`
}

type geminiCandidate struct {
	Content struct {
		Parts []geminiResponsePart `json:"parts"`
	} `json:"content"`
	FinishReason string `json:"finishReason"`
}

type geminiResponsePart struct {
	Thought          bool                `json:"thought"`
	Text             string              `json:"text"`
	FunctionCall     *geminiResponseCall `json:"functionCall"`
	ThoughtSignature string              `json:"thoughtSignature"`
}

type geminiResponseCall struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type geminiUsageMetadata struct {
	PromptTokenCount        uint64 `json:"promptTokenCount"`
	CachedContentTokenCount uint64 `json:"cachedContentTokenCount"`
	CandidatesTokenCount    uint64 `json:"candidatesTokenCount"`
	ThoughtsTokenCount      uint64 `json:"thoughtsTokenCount"`
	TotalTokenCount         uint64 `json:"totalTokenCount"`
}

type geminiPromptFeedback struct {
	BlockReason        string `json:"blockReason"`
	BlockReasonMessage string `json:"blockReasonMessage"`
}

type geminiStreamError struct {
	Message string          `json:"message"`
	Code    json.RawMessage `json:"code"`
	Status  string          `json:"status"`
}
