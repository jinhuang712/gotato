package models

import (
	"cmp"
	"slices"
	"strings"
)

// limitMessageBytes is the Details["limit"] of the error for a reply over
// its bound: the name of the bound, as a Session's limits name it.
const limitMessageBytes = "MaxMessageBytes"

// ReplyBuilder builds the assistant Message of one model call from the
// ModelEvents of its stream, one event at a time. A caller that does
// something with each event, such as showing its text as it arrives, adds the
// event and then acts on it.
type ReplyBuilder struct {
	message  Message
	maxBytes uint64
	// size counts the bytes of the reply received so far (text, reasoning,
	// signatures, Tool Calls), to stop a reply that never ends before it is
	// larger than maxBytes. It counts the content, not its JSON encoding.
	size uint64
	done bool
}

// NewReplyBuilder starts a reply whose Message takes its ID, RunID and Model
// from start. maxMessageBytes bounds the bytes of the reply's content; zero
// means no bound.
func NewReplyBuilder(start Message, maxMessageBytes uint64) *ReplyBuilder {
	return &ReplyBuilder{
		message:  Message{ID: start.ID, RunID: start.RunID, Role: RoleAssistant, Model: start.Model},
		maxBytes: maxMessageBytes,
	}
}

// Add adds one ModelEvent to the reply. It refuses an event of an unknown
// kind, a Tool Call without an ID or a Tool or with an ID already used, and
// an event that would make the reply larger than its bound; a refused event
// is not applied, so what CutOff keeps stays within the bound.
func (b *ReplyBuilder) Add(event ModelEvent) *RuntimeError {
	if event.Model != "" {
		b.message.Model = event.Model
	}
	switch event.Kind {
	case ModelEventKindTextDelta:
		if event.Text == "" {
			namePhase(b.message.Parts, event.Phase)
			return nil
		}
		return b.addPart(ContentPart{Kind: ContentKindText, Text: event.Text, Phase: event.Phase})
	case ModelEventKindReasoningDelta:
		return b.addPart(ContentPart{Kind: ContentKindReasoning, Text: event.Text, Phase: event.Phase})
	case ModelEventKindReasoningDone:
		// The Done signs the block its deltas opened (see signReasoning).
		if err := b.grow(len(event.ReasoningArtifact)); err != nil {
			return err
		}
		b.message.Parts = signReasoning(b.message.Parts, event.ReasoningArtifact)
	case ModelEventKindToolCallOpened:
		// The call itself comes whole with its ModelEventKindToolCall.
	case ModelEventKindToolCall:
		return b.addToolCall(event.ToolCall)
	case ModelEventKindUsage:
		b.message.Usage = event.Usage
	case ModelEventKindDone:
		b.addDone(event.StopReason, event.Usage)
	default:
		return runtimeError(CodeModelProtocolFailure, "ModelStream", "unknown Model event", nil)
	}
	return nil
}

// Done reports whether the stream's Done event has been added: the reply is
// complete.
func (b *ReplyBuilder) Done() bool { return b.done }

// Message is the reply as built so far, with the text and reasoning deltas
// merged into one Part per block and its Usage set.
func (b *ReplyBuilder) Message() Message {
	m := b.message
	m.Parts = coalesceDeltas(m.Parts)
	return m
}

// CutOff is what a caller keeps of a reply whose stream broke: the text
// received so far, marked StopReasonCutOff, or no Message when no text
// arrived. Reasoning and Tool calls are left out: a provider takes reasoning
// back only whole and signed, and a Tool call that is never answered cannot
// be sent. It carries no Usage.
func (b *ReplyBuilder) CutOff() Message {
	parts := make([]ContentPart, 0, len(b.message.Parts))
	for _, part := range b.message.Parts {
		if part.Kind == ContentKindText && part.Text != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return Message{}
	}
	return Message{ID: b.message.ID, RunID: b.message.RunID, Role: RoleAssistant, Parts: coalesceDeltas(parts), StopReason: StopReasonCutOff, Model: b.message.Model}
}

// addPart adds a text or reasoning delta to the reply.
func (b *ReplyBuilder) addPart(delta ContentPart) *RuntimeError {
	if delta.Text == "" {
		return nil
	}
	if err := b.grow(len(delta.Text)); err != nil {
		return err
	}
	b.message.Parts = append(b.message.Parts, delta)
	return nil
}

// namePhase gives phase to the text at the end of parts that has none.
func namePhase(parts []ContentPart, phase TextPhase) {
	for i := len(parts) - 1; i >= 0 && parts[i].Kind == ContentKindText && parts[i].Phase == ""; i-- {
		parts[i].Phase = phase
	}
}

// addToolCall adds a Tool call the Model made to the reply.
func (b *ReplyBuilder) addToolCall(call *ToolCall) *RuntimeError {
	if call != nil {
		if err := b.grow(len(call.ID) + len(call.ToolID) + len(call.Arguments) + len(call.Signature)); err != nil {
			return err
		}
	}
	calls, err := appendToolCall(b.message.ToolCalls, call)
	if err != nil {
		return err
	}
	b.message.ToolCalls = calls
	return nil
}

// addDone completes the reply with its stop reason, and its usage when the
// Done carries one. A reply with Tool Calls stopped for them, unless the output
// limit cut it off: StopReasonMaxTokens stays, so whoever reads the reply sees
// the cut-off.
func (b *ReplyBuilder) addDone(stop StopReason, usage Usage) {
	b.done = true
	b.message.StopReason = cmp.Or(stop, StopReasonEndTurn)
	if len(b.message.ToolCalls) > 0 && stop != StopReasonMaxTokens {
		b.message.StopReason = StopReasonToolCalls
	}
	if usage != (Usage{}) {
		b.message.Usage = usage
	}
}

// grow adds n bytes to the reply and refuses the event that would make the
// reply larger than its bound.
// [LIVENESS] a never-ending reply would grow in memory past its bound.
func (b *ReplyBuilder) grow(n int) *RuntimeError {
	if b.maxBytes != 0 && b.size+uint64(n) > b.maxBytes {
		err := runtimeError(CodeLimitExceeded, "ModelStream", "maximum Message bytes exceeded", nil)
		err.Details = map[string]string{"limit": limitMessageBytes}
		return err
	}
	b.size += uint64(n)
	return nil
}

// signReasoning attaches a reasoning artifact to the reasoning block the
// Model just finished. A block that streamed no deltas (redacted, or with its
// display omitted) finds the last reasoning Part already signed, and gets a
// Part of its own instead of overwriting that signature.
func signReasoning(parts []ContentPart, artifact []byte) []ContentPart {
	index := -1
	for i, part := range slices.Backward(parts) {
		if part.Kind == ContentKindReasoning {
			index = i
			break
		}
	}
	if index == -1 || len(parts[index].Signature) > 0 {
		parts = append(parts, ContentPart{Kind: ContentKindReasoning})
		index = len(parts) - 1
	}
	parts[index].Signature = slices.Clone(artifact)
	return parts
}

// appendToolCall adds a call the Model made to calls, as a copy. A call
// without an ID or a Tool, or with an ID already used, is a protocol failure.
func appendToolCall(calls []ToolCall, call *ToolCall) ([]ToolCall, *RuntimeError) {
	if call == nil || call.ID == "" || call.ToolID == "" {
		return nil, runtimeError(CodeModelProtocolFailure, "ModelStream", "invalid Tool Call", nil)
	}
	for _, existing := range calls {
		if existing.ID == call.ID {
			return nil, runtimeError(CodeModelProtocolFailure, "ModelStream", "duplicate Tool Call ID", nil)
		}
	}
	added := *call
	added.Arguments = slices.Clone(added.Arguments)
	added.Signature = slices.Clone(added.Signature)
	return append(calls, added), nil
}

// coalesceDeltas merges the Parts that streamed deltas produced into one Part
// per contiguous block of text or of reasoning in one phase, so a reply is stored and
// replayed as the blocks the provider sent rather than as its fragments. A
// Reasoning block closes when its signature arrives
// (ModelEventKindReasoningDone), so a following Reasoning delta starts a new
// block. Other Parts are kept as is.
func coalesceDeltas(parts []ContentPart) []ContentPart {
	if len(parts) <= 1 {
		return parts
	}
	c := deltaCoalescer{out: make([]ContentPart, 0, len(parts)), open: -1}
	for _, part := range parts {
		c.add(part)
	}
	c.flush()
	return c.out
}

// deltaCoalescer holds the Parts coalesceDeltas has built so far and the
// text of the block still receiving deltas.
type deltaCoalescer struct {
	out  []ContentPart
	text strings.Builder
	open int // index in out of the block still receiving deltas
}

// flush closes the block still receiving deltas, if any.
func (c *deltaCoalescer) flush() {
	if c.open >= 0 {
		c.out[c.open].Text = c.text.String()
		c.text.Reset()
		c.open = -1
	}
}

// add appends part to the open block when it continues it, and as a Part of
// its own otherwise.
func (c *deltaCoalescer) add(part ContentPart) {
	mergeable := mergeableDelta(part)
	if c.open >= 0 && mergeable && part.Kind == c.out[c.open].Kind && part.Phase == c.out[c.open].Phase {
		c.text.WriteString(part.Text)
		c.out[c.open].Signature = part.Signature
	} else {
		c.flush()
		c.out = append(c.out, part)
		if mergeable {
			c.open = len(c.out) - 1
			c.text.WriteString(part.Text)
		}
	}
	if c.open >= 0 && len(c.out[c.open].Signature) > 0 {
		c.flush()
	}
}

// mergeableDelta reports whether part is a plain text or reasoning delta that
// can join the block before it.
func mergeableDelta(part ContentPart) bool {
	return (part.Kind == ContentKindText || part.Kind == ContentKindReasoning) && part.Data == nil && part.MIMEType == "" && part.Metadata == nil
}
