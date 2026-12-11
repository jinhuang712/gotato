package wire

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// geminiDecoder reads the reply of one Gemini streamGenerateContent attempt.
type geminiDecoder struct {
	nameMap     map[string]string
	queue       []models.ModelEvent
	finish      models.StopReason
	usage       models.Usage
	hasUsage    bool
	model       string
	sawToolCall bool
	callSeq     int
	thoughtOpen bool
	thoughtText strings.Builder
	thoughtSig  string
	finished    bool
}

func newGeminiDecoder(names map[string]string) *geminiDecoder {
	return &geminiDecoder{nameMap: names}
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

// Decode reads one chunk. A stream that ends with no finishReason is handed back
// to the stream loop as an interruption so a cut stream restarts.
func (s *geminiDecoder) Decode(event SSEEvent) ([]models.ModelEvent, bool, error) {
	err := s.decode(event)
	out := s.queue
	s.queue = nil
	return out, s.finished, err
}

func (s *geminiDecoder) decode(event SSEEvent) error {
	if event.End {
		if s.finish != "" {
			s.finishStream()
		}
		return nil
	}
	data := event.Data
	if data == "[DONE]" {
		if s.finish != "" {
			s.finishStream()
		}
		return nil
	}
	if data == "" {
		return nil
	}
	var chunk geminiResponseChunk
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		return fmt.Errorf("model: invalid SSE chunk: %w", err)
	}
	if err := s.processResponse(chunk); err != nil {
		s.finished = true
		return err
	}
	return nil
}

func (s *geminiDecoder) processResponse(chunk geminiResponseChunk) error {
	if chunk.Error != nil {
		return geminiFailureFromError(chunk.Error)
	}
	if chunk.ModelVersion != "" {
		s.model = chunk.ModelVersion
	}
	if chunk.UsageMetadata != nil {
		s.processUsage(chunk.UsageMetadata)
	}
	if len(chunk.Candidates) == 0 {
		if chunk.PromptFeedback != nil && chunk.PromptFeedback.BlockReason != "" {
			reason := chunk.PromptFeedback.BlockReason
			msg := "Gemini blocked the prompt: " + reason
			if chunk.PromptFeedback.BlockReasonMessage != "" {
				msg += ": " + chunk.PromptFeedback.BlockReasonMessage
			}
			return Failure{Message: msg, Code: reason}
		}
		return nil
	}
	return s.processCandidate(chunk.Candidates[0])
}

func geminiFailureFromError(e *geminiStreamError) error {
	msg := e.Message
	if msg == "" {
		msg = e.Status
	}
	if msg == "" {
		msg = "stream error"
	}
	return Failure{Message: "Gemini stream error: " + msg, Code: errorCode(e.Code), Type: e.Status}
}

func (s *geminiDecoder) processUsage(u *geminiUsageMetadata) {
	output := u.CandidatesTokenCount + u.ThoughtsTokenCount
	total := u.TotalTokenCount
	if total == 0 {
		total = u.PromptTokenCount + output
	}
	s.usage = models.Usage{
		InputTokens:     u.PromptTokenCount,
		OutputTokens:    output,
		TotalTokens:     total,
		CacheReadTokens: min(u.CachedContentTokenCount, u.PromptTokenCount),
	}
	s.hasUsage = true
}

func (s *geminiDecoder) processCandidate(c geminiCandidate) error {
	for _, part := range c.Content.Parts {
		if err := s.processPart(part); err != nil {
			return err
		}
	}
	if c.FinishReason != "" {
		stop, ok := geminiStopReason(c.FinishReason)
		if !ok {
			return protocolFailure("Gemini stream ended with the unknown finishReason %q", c.FinishReason)
		}
		s.finish = stop
	}
	return nil
}

func (s *geminiDecoder) processPart(part geminiResponsePart) error {
	if part.Thought {
		s.thoughtOpen = true
		if part.Text != "" {
			s.thoughtText.WriteString(part.Text)
			s.queue = append(s.queue, models.ModelEvent{Kind: models.ModelEventKindReasoningDelta, Text: part.Text})
		}
		if part.ThoughtSignature != "" {
			s.thoughtSig = part.ThoughtSignature
		}
		return nil
	}
	s.flushThought()
	if part.FunctionCall != nil {
		return s.processFunctionCall(part.FunctionCall, part.ThoughtSignature)
	}
	if part.Text != "" {
		s.queue = append(s.queue, models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: part.Text})
	}
	if part.ThoughtSignature != "" {
		s.queue = append(s.queue, models.ModelEvent{
			Kind:              models.ModelEventKindReasoningDone,
			ReasoningArtifact: marshalGeminiThought(false, "", part.ThoughtSignature),
		})
	}
	return nil
}

func (s *geminiDecoder) flushThought() {
	if !s.thoughtOpen {
		return
	}
	artifact := marshalGeminiThought(true, s.thoughtText.String(), s.thoughtSig)
	s.thoughtOpen = false
	s.thoughtText.Reset()
	s.thoughtSig = ""
	s.queue = append(s.queue, models.ModelEvent{Kind: models.ModelEventKindReasoningDone, ReasoningArtifact: artifact})
}

func marshalGeminiThought(thought bool, text, sig string) []byte {
	b, _ := json.Marshal(geminiThoughtArtifact{
		GeminiThought:    true,
		Thought:          thought,
		Text:             text,
		ThoughtSignature: sig,
	})
	return b
}

func (s *geminiDecoder) processFunctionCall(call *geminiResponseCall, sig string) error {
	if call.Name == "" {
		return protocolFailure("Gemini functionCall is missing name")
	}
	s.callSeq++
	id := call.ID
	if id == "" {
		id = fmt.Sprintf("%s%d", geminiSyntheticCallIDPrefix, s.callSeq)
	}
	name := call.Name
	if original, ok := s.nameMap[name]; ok {
		name = original
	}
	args := strings.TrimSpace(string(call.Args))
	if args == "" || args == "null" {
		args = "{}"
	}
	var callSig []byte
	if sig != "" {
		callSig, _ = json.Marshal(geminiCallSignature{Google: &geminiGoogleSignature{ThoughtSignature: sig}})
	}
	s.sawToolCall = true
	s.queue = append(s.queue,
		toolCallOpened(s.nameMap, id, call.Name),
		models.ModelEvent{
			Kind: models.ModelEventKindToolCall,
			ToolCall: &models.ToolCall{
				ID:        models.ToolCallID(id),
				ToolID:    name,
				Arguments: []byte(args),
				Signature: callSig,
			},
		},
	)
	return nil
}

func (s *geminiDecoder) finishStream() {
	s.flushThought()
	stop := s.finish
	if stop == models.StopReasonEndTurn && s.sawToolCall {
		stop = models.StopReasonToolCalls
	}
	if s.hasUsage {
		s.queue = append(s.queue, models.ModelEvent{Kind: models.ModelEventKindUsage, Usage: s.usage})
	}
	s.queue = append(s.queue, models.ModelEvent{
		Kind:       models.ModelEventKindDone,
		StopReason: stop,
		Usage:      s.usage,
		Model:      s.model,
	})
	s.finished = true
}

func geminiStopReason(reason string) (models.StopReason, bool) {
	switch reason {
	case "STOP":
		return models.StopReasonEndTurn, true
	case "MAX_TOKENS":
		return models.StopReasonMaxTokens, true
	case "SAFETY", "RECITATION", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII",
		"IMAGE_SAFETY", "IMAGE_PROHIBITED_CONTENT", "IMAGE_RECITATION", "IMAGE_OTHER", "NO_IMAGE",
		"MALFORMED_FUNCTION_CALL", "UNEXPECTED_TOOL_CALL", "TOO_MANY_TOOL_CALLS",
		"MISSING_THOUGHT_SIGNATURE", "LANGUAGE", "OTHER":
		return models.StopReasonError, true
	default:
		return "", false
	}
}
