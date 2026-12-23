package wire

import (
	"cmp"
	"crypto/rand"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// geminiDecoder reads the reply of one Gemini streamGenerateContent attempt.
type geminiDecoder struct {
	replyEvents

	finish models.StopReason
	// spent is the usage the last chunk that had one reported, or nil.
	spent *geminiUsageMetadata
	// thought is the thought in progress, or nil.
	thought *geminiThought
	// callIDs is what the IDs made up in this reply begin with, and madeUp how
	// many there are.
	callIDs string
	madeUp  int
}

// geminiThought is a thought as far as it streamed.
type geminiThought struct {
	text      strings.Builder
	signature string
}

func newGeminiDecoder(names toolNames) *geminiDecoder {
	return &geminiDecoder{names: names, callIDs: geminiSyntheticCallIDPrefix + rand.Text() + "_"}
}

// Decode reads one chunk. A body that ends with no finishReason is handed back
// to the stream loop as an interruption, so a cut stream restarts.
func (d *geminiDecoder) Decode(event SSEEvent) ([]models.ModelEvent, bool, error) {
	if event.End || event.Data == "[DONE]" {
		if d.finish != "" {
			d.complete()
		}
		return d.take(nil)
	}
	if event.Data == "" {
		return d.take(nil)
	}
	var chunk geminiResponseChunk
	if err := readEvent(event.Data, &chunk); err != nil {
		return d.take(err)
	}
	return d.take(d.process(chunk))
}

func (d *geminiDecoder) process(chunk geminiResponseChunk) error {
	if chunk.Error != nil {
		return chunk.Error.during("Gemini stream error")
	}
	if chunk.ModelVersion != "" {
		d.model = chunk.ModelVersion
	}
	if chunk.UsageMetadata != nil {
		d.spent = chunk.UsageMetadata
	}
	if len(chunk.Candidates) > 0 {
		return d.candidate(chunk.Candidates[0])
	}
	if chunk.PromptFeedback != nil && chunk.PromptFeedback.BlockReason != "" {
		return chunk.PromptFeedback.failure()
	}
	return nil
}

// failure is the refusal of a prompt.
func (f geminiPromptFeedback) failure() Failure {
	message := "Gemini blocked the prompt: " + f.BlockReason
	if f.BlockReasonMessage != "" {
		message += ": " + f.BlockReasonMessage
	}
	return Failure{Message: message, Code: f.BlockReason}
}

func (d *geminiDecoder) candidate(candidate geminiCandidate) error {
	for _, part := range candidate.Content.Parts {
		if err := d.part(part); err != nil {
			return err
		}
	}
	if candidate.FinishReason != "" {
		stop, ok := geminiStopReason(candidate.FinishReason)
		if !ok {
			return protocolFailure("Gemini stream ended with the unknown finishReason %q", candidate.FinishReason)
		}
		d.finish = stop
	}
	return nil
}

func (d *geminiDecoder) part(part geminiResponsePart) error {
	if part.Thought {
		d.think(part)
		return nil
	}
	d.endThought()
	if part.FunctionCall != nil {
		return d.functionCall(part.FunctionCall, part.ThoughtSignature)
	}
	d.text(part.Text, "")
	if part.ThoughtSignature != "" {
		d.signed(artifactJSON(geminiThoughtArtifact{GeminiThought: true, ThoughtSignature: part.ThoughtSignature}))
	}
	return nil
}

// think adds a part to the thought in progress.
func (d *geminiDecoder) think(part geminiResponsePart) {
	if d.thought == nil {
		d.thought = &geminiThought{}
	}
	d.thought.text.WriteString(part.Text)
	d.reasoning(part.Text, "")
	if part.ThoughtSignature != "" {
		d.thought.signature = part.ThoughtSignature
	}
}

// endThought signs the thought in progress, if there is one.
func (d *geminiDecoder) endThought() {
	if d.thought == nil {
		return
	}
	d.signed(artifactJSON(geminiThoughtArtifact{
		GeminiThought: true, Thought: true, Text: d.thought.text.String(), ThoughtSignature: d.thought.signature,
	}))
	d.thought = nil
}

func (d *geminiDecoder) functionCall(call *geminiResponseCall, thoughtSignature string) error {
	if call.Name == "" {
		return protocolFailure("Gemini functionCall is missing name")
	}
	id := call.ID
	if id == "" {
		// A Session finds a Tool Result by its call's ID, so an ID made up
		// here is one no other reply has.
		d.madeUp++
		id = fmt.Sprintf("%s%d", d.callIDs, d.madeUp)
	}
	var signature []byte
	if thoughtSignature != "" {
		signature = artifactJSON(geminiCallSignature{Google: &geminiGoogleSignature{ThoughtSignature: thoughtSignature}})
	}
	d.opened(id, call.Name)
	d.call(id, call.Name, string(call.Args), signature)
	return nil
}

func (d *geminiDecoder) complete() {
	d.endThought()
	if d.spent != nil {
		d.used(d.spent.usage())
	}
	d.done(d.finish)
}

// usage counts the thoughts as output, which the provider reports apart.
func (u geminiUsageMetadata) usage() models.Usage {
	output := u.CandidatesTokenCount + u.ThoughtsTokenCount
	return models.Usage{
		InputTokens:     u.PromptTokenCount,
		OutputTokens:    output,
		TotalTokens:     cmp.Or(u.TotalTokenCount, u.PromptTokenCount+output),
		CacheReadTokens: min(u.CachedContentTokenCount, u.PromptTokenCount),
	}
}

// geminiStopReason maps a finishReason; ok is false for one it does not know,
// which fails the stream rather than ending the Turn cleanly.
func geminiStopReason(reason string) (stop models.StopReason, ok bool) {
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
	}
	return "", false
}
