package models

import (
	"bytes"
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
	// message is the reply without the block still open.
	message Message
	open    openBlock

	maxBytes uint64
	// size counts the bytes of the reply received so far (text, reasoning,
	// signatures, Tool Calls), to stop a reply that never ends before it is
	// larger than maxBytes. It counts the content, not its JSON encoding.
	size uint64
	done bool
}

// openBlock is the text or the reasoning that still receives deltas. Its Kind
// is empty when there is none.
type openBlock struct {
	kind       ContentKind
	phase      TextPhase
	afterCalls int
	text       strings.Builder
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
// kind, a Tool Call without an ID or a Tool or with an ID already used, a Done
// that says the reply ended in an error, and an event that would make the reply
// larger than its bound; a refused event is not applied, so what CutOff keeps
// stays within the bound.
func (b *ReplyBuilder) Add(event ModelEvent) *RuntimeError {
	if err := b.apply(event); err != nil {
		return err
	}
	b.message.Model = cmp.Or(event.Model, b.message.Model)
	return nil
}

func (b *ReplyBuilder) apply(event ModelEvent) *RuntimeError {
	switch event.Kind {
	case ModelEventKindTextDelta:
		if event.Text == "" {
			b.namePhase(event.Phase)
			return nil
		}
		return b.addDelta(ContentKindText, event)
	case ModelEventKindReasoningDelta:
		return b.addDelta(ContentKindReasoning, event)
	case ModelEventKindReasoningDone:
		return b.sign(event.ReasoningArtifact)
	case ModelEventKindToolCallOpened:
		// The call itself comes whole with its ModelEventKindToolCall.
	case ModelEventKindToolCall:
		return b.addToolCall(event.ToolCall)
	case ModelEventKindUsage:
		b.message.Usage = event.Usage
	case ModelEventKindDone:
		return b.addDone(event.StopReason, event.Usage)
	default:
		return runtimeError(CodeModelProtocolFailure, "ModelStream", "unknown Model event", nil)
	}
	return nil
}

// Done reports whether the stream's Done event has been added: the reply is
// complete.
func (b *ReplyBuilder) Done() bool { return b.done }

// Message is the reply as built so far, with one Part for each block of text
// or of reasoning and its Usage set. It is a copy: what is added later does not
// change it.
func (b *ReplyBuilder) Message() Message {
	m := b.message.Clone()
	m.Parts = b.open.appendTo(m.Parts)
	return m
}

// CutOff is what a caller keeps of a reply whose stream broke: the text
// received so far, marked StopReasonCutOff, or no Message when no text
// arrived. Reasoning and Tool calls are left out: a provider takes reasoning
// back only whole and signed, and a Tool call that is never answered cannot
// be sent, so the texts around one are one text. It carries no Usage.
func (b *ReplyBuilder) CutOff() Message {
	received := b.Message()
	var parts []ContentPart
	for _, part := range received.Parts {
		if part.Kind == ContentKindText {
			part.AfterCalls = 0
			parts = appendBlock(parts, part)
		}
	}
	if len(parts) == 0 {
		return Message{}
	}
	return Message{ID: received.ID, RunID: received.RunID, Role: RoleAssistant, Parts: parts, StopReason: StopReasonCutOff, Model: received.Model}
}

// appendTo is parts with the open block after them, if there is one.
func (o *openBlock) appendTo(parts []ContentPart) []ContentPart {
	if o.kind == "" {
		return parts
	}
	return appendBlock(parts, ContentPart{Kind: o.kind, Text: o.text.String(), Phase: o.phase, AfterCalls: o.afterCalls})
}

// appendBlock adds a block to parts. It joins the block before it when that is
// of the same kind and phase, with no call between them, and not signed, since
// the two are then one.
func appendBlock(parts []ContentPart, block ContentPart) []ContentPart {
	if last := len(parts) - 1; last >= 0 && continues(block, parts[last]) {
		parts[last].Text += block.Text
		return parts
	}
	return append(parts, block)
}

// continues reports whether block goes on with the block before it.
func continues(block, before ContentPart) bool {
	return before.Kind == block.Kind && before.Phase == block.Phase &&
		before.AfterCalls == block.AfterCalls && len(before.Signature) == 0
}

// closeBlock makes a Part of the open block, if there is one.
func (b *ReplyBuilder) closeBlock() {
	b.message.Parts = b.open.appendTo(b.message.Parts)
	b.open = openBlock{}
}

// addDelta adds a text or reasoning delta to the block it continues, or opens
// a new one.
func (b *ReplyBuilder) addDelta(kind ContentKind, event ModelEvent) *RuntimeError {
	if event.Text == "" {
		return nil
	}
	if err := b.grow(len(event.Text)); err != nil {
		return err
	}
	if b.open.kind != kind || b.open.phase != event.Phase {
		b.closeBlock()
		b.open.kind, b.open.phase, b.open.afterCalls = kind, event.Phase, len(b.message.ToolCalls)
	}
	b.open.text.WriteString(event.Text)
	return nil
}

// namePhase gives phase to the text just received, when it has none.
func (b *ReplyBuilder) namePhase(phase TextPhase) {
	if b.open.kind == ContentKindText && b.open.phase == "" {
		b.open.phase = phase
	}
}

// sign attaches a reasoning artifact to the last block of reasoning, which may
// arrive when text has begun after it. A block that streamed no deltas
// (redacted, or with its display omitted) finds the last one already signed,
// and gets a Part of its own instead of overwriting that signature.
func (b *ReplyBuilder) sign(artifact []byte) *RuntimeError {
	if err := b.grow(len(artifact)); err != nil {
		return err
	}
	artifact = slices.Clone(artifact)
	if b.open.kind == ContentKindReasoning {
		b.closeBlock()
	}
	for i, part := range slices.Backward(b.message.Parts) {
		if part.Kind == ContentKindReasoning && len(part.Signature) == 0 {
			b.message.Parts[i].Signature = artifact
			return nil
		}
		if part.Kind == ContentKindReasoning {
			break
		}
	}
	b.closeBlock()
	b.message.Parts = append(b.message.Parts, ContentPart{
		Kind: ContentKindReasoning, Signature: artifact, AfterCalls: len(b.message.ToolCalls),
	})
	return nil
}

// addToolCall adds a copy of a Tool Call the Model made. One without an ID or a
// Tool, or with an ID already used, is a protocol failure.
func (b *ReplyBuilder) addToolCall(call *ToolCall) *RuntimeError {
	if call == nil || call.ID == "" || call.ToolID == "" {
		return runtimeError(CodeModelProtocolFailure, "ModelStream", "invalid Tool Call", nil)
	}
	if slices.ContainsFunc(b.message.ToolCalls, func(made ToolCall) bool { return made.ID == call.ID }) {
		return runtimeError(CodeModelProtocolFailure, "ModelStream", "duplicate Tool Call ID", nil)
	}
	if err := b.grow(len(call.ID) + len(call.ToolID) + len(call.Arguments) + len(call.Signature)); err != nil {
		return err
	}
	b.closeBlock()
	b.message.ToolCalls = append(b.message.ToolCalls, cloneToolCall(*call))
	return nil
}

// addDone completes the reply with its stop reason, and its usage when the
// Done carries one. A reply with Tool Calls stopped for them, unless the output
// limit cut it off: StopReasonMaxTokens stays, so whoever reads the reply sees
// the cut-off.
func (b *ReplyBuilder) addDone(stop StopReason, usage Usage) *RuntimeError {
	if stop == StopReasonError {
		return runtimeError(CodeModelFailure, "ModelStream", "the model ended its reply with an error", nil)
	}
	b.done = true
	b.message.StopReason = cmp.Or(stop, StopReasonEndTurn)
	if len(b.message.ToolCalls) > 0 && stop != StopReasonMaxTokens {
		b.message.StopReason = StopReasonToolCalls
	}
	b.settleArguments()
	if usage != (Usage{}) {
		b.message.Usage = usage
	}
	return nil
}

// settleArguments gives {} to each call for which the Model wrote no arguments,
// or null: it takes none. The last call of a reply that the output limit cut off
// has none instead. It is then refused, and the Model makes it again.
//
// [DATA-LOSS] the call would run on none of the arguments that the Model was about to write.
func (b *ReplyBuilder) settleArguments() {
	calls := b.message.ToolCalls
	for i := range calls {
		if written := string(bytes.TrimSpace(calls[i].Arguments)); written != "" && written != "null" {
			continue
		}
		calls[i].Arguments = []byte("{}")
		if b.message.StopReason == StopReasonMaxTokens && i == len(calls)-1 {
			calls[i].Arguments = nil
		}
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
