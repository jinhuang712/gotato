package gotato

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
)

// replyBytes counts the text and the reasoning of a reply.
func replyBytes(message core.Message) (text, reasoning uint64) {
	for _, part := range message.Parts {
		switch part.Kind {
		case core.ContentKindText:
			text += uint64(len(part.Text))
		case core.ContentKindReasoning:
			reasoning += uint64(len(part.Text))
		}
	}
	return text, reasoning
}

// readAssistant streams one reply from the Model and returns it with its
// Usage. After the stream has started, a failure returns what was received as
// a cut-off reply together with the error.
func (a *Session) readAssistant(ctx context.Context, runID core.RunID, turn core.TurnNumber, assistantID core.MessageID, request core.ModelRequest) (core.Message, core.Usage, *core.RuntimeError) {
	modelCtx, cancel := boundedContext(ctx, a.def.limits.ModelCallDeadline)
	defer cancel()
	// An Interrupt cancels this call; one that is waiting already does, now.
	a.run.mu.Lock()
	a.run.callCancel = cancel
	if a.queue.interrupting() {
		cancel()
	}
	a.run.mu.Unlock()
	defer func() {
		a.run.mu.Lock()
		a.run.callCancel = nil
		a.run.mu.Unlock()
	}()
	reader := &assistantReader{
		a: a, ctx: ctx, runID: runID, turn: turn,
		assistant:   core.Message{ID: assistantID, RunID: runID, Role: core.RoleAssistant},
		partStarted: time.Now(),
	}
	modelCtx = core.WithModelRetryReporter(modelCtx, reader.retried)
	stream, err := a.openStream(modelCtx, request)
	if err != nil {
		return core.Message{}, core.Usage{}, classifyModelError(err, ctx, modelCtx, a.def.limits.ModelCallDeadline)
	}
	if stream == nil {
		return core.Message{}, core.Usage{}, runtimeError(core.CodeModelFailure, "Model.Stream", "Model returned a nil stream", nil)
	}
	defer closeStream(stream)
	return reader.read(modelCtx, stream)
}

// openStream calls Model.Stream; a panic in it is an error.
func (a *Session) openStream(ctx context.Context, request core.ModelRequest) (stream core.ModelStream, err error) {
	defer recoverPanic("Model", &err)
	return a.def.model.Stream(ctx, request)
}

// closeStream closes a stream, and ignores its error and its panic.
// [LIVENESS] a Close that panics must not end the Run that already has its reply.
func closeStream(stream core.ModelStream) {
	_ = callHost("Model", stream.Close)
}

// receive calls ModelStream.Recv; a panic in it is an error.
func receive(ctx context.Context, stream core.ModelStream) (event core.ModelEvent, err error) {
	defer recoverPanic("Model", &err)
	return stream.Recv(ctx)
}

// assistantReader is the state of one reply while its stream is read: the
// Message built so far, its Usage, and the text not yet stored as a part.
type assistantReader struct {
	a         *Session
	ctx       context.Context // the Run's, for writes; the stream has its own
	runID     core.RunID
	turn      core.TurnNumber
	assistant core.Message
	usage     core.Usage
	complete  bool
	// size counts the bytes of the reply received so far (text, reasoning,
	// signatures, Tool Calls), to stop a reply that never ends before it is
	// larger than CoreLimits.MaxMessageBytes. It counts the content, not its
	// JSON encoding, so the check at commit stays the exact one.
	size uint64
	// A streaming reply is stored in parts, every second or every few KiB, so
	// a crash loses at most the last part of it. Without a store there is
	// nothing to lose.
	partText, partReasoning strings.Builder
	partStarted             time.Time
	// writeErr is the first failed write of a retry. The Model reports a retry
	// from inside Recv, which has no error of the Session's to return, so read
	// ends the reply with it.
	writeErr *core.RuntimeError
}

// read receives Model events until the stream completes, and returns the
// reply.
func (r *assistantReader) read(modelCtx context.Context, stream core.ModelStream) (core.Message, core.Usage, *core.RuntimeError) {
	for !r.complete {
		modelEvent, recvErr := receive(modelCtx, stream)
		// [DATA-LOSS] a retry whose Events the Journal refused fails the Run, or the Run completes over a Record that lacks them.
		if r.writeErr != nil {
			return r.broken(r.writeErr)
		}
		if recvErr != nil {
			if errors.Is(recvErr, io.EOF) {
				return r.broken(runtimeError(core.CodeModelProtocolFailure, "ModelStream", "stream ended without completion", recvErr))
			}
			return r.broken(classifyModelError(recvErr, r.ctx, modelCtx, r.a.def.limits.ModelCallDeadline))
		}
		if err := r.apply(modelEvent); err != nil {
			return r.broken(err)
		}
	}
	r.assistant.Parts = coalesceDeltas(r.assistant.Parts)
	r.assistant.Usage = r.usage
	return r.assistant, r.usage, nil
}

// broken ends a reply whose stream has started and failed: what was received
// is kept as a cut-off reply, so what the Model said is not lost.
func (r *assistantReader) broken(err *core.RuntimeError) (core.Message, core.Usage, *core.RuntimeError) {
	partial := cutOffReply(r.assistant)
	partial.Usage = r.usage
	return partial, r.usage, err
}

// apply adds one Model event to the reply.
func (r *assistantReader) apply(modelEvent core.ModelEvent) *core.RuntimeError {
	if modelEvent.Model != "" {
		r.assistant.Model = modelEvent.Model
	}
	switch modelEvent.Kind {
	case core.ModelEventKindTextDelta:
		return r.applyText(modelEvent.Text)
	case core.ModelEventKindReasoningDelta:
		return r.applyReasoning(modelEvent.Text)
	case core.ModelEventKindReasoningDone:
		// The Done signs the block its deltas opened (see signReasoning).
		if err := r.grow(len(modelEvent.ReasoningArtifact)); err != nil {
			return err
		}
		r.assistant.Parts = signReasoning(r.assistant.Parts, modelEvent.ReasoningArtifact)
	case core.ModelEventKindToolCall:
		return r.applyToolCall(modelEvent.ToolCall)
	case core.ModelEventKindUsage:
		r.usage = modelEvent.Usage
	case core.ModelEventKindDone:
		r.applyDone(modelEvent.StopReason, modelEvent.Usage)
	default:
		return runtimeError(core.CodeModelProtocolFailure, "ModelStream", "unknown Model event", nil)
	}
	return nil
}

// applyText adds a text delta to the reply and sends it.
func (r *assistantReader) applyText(text string) *core.RuntimeError {
	if text == "" {
		return nil
	}
	if err := r.grow(len(text)); err != nil {
		return err
	}
	a := r.a
	r.assistant.Parts = append(r.assistant.Parts, core.ContentPart{Kind: core.ContentKindText, Text: text})
	a.send(TextDelta{Header: a.deltaHeader(r.runID, r.turn), MessageID: r.assistant.ID, Text: text})
	r.partText.WriteString(text)
	return r.writePart()
}

// applyReasoning adds a reasoning delta to the reply and sends it.
func (r *assistantReader) applyReasoning(text string) *core.RuntimeError {
	if text == "" {
		return nil
	}
	if err := r.grow(len(text)); err != nil {
		return err
	}
	a := r.a
	r.assistant.Parts = append(r.assistant.Parts, core.ContentPart{Kind: core.ContentKindReasoning, Text: text})
	a.send(ReasoningDelta{Header: a.deltaHeader(r.runID, r.turn), MessageID: r.assistant.ID, Text: text})
	r.partReasoning.WriteString(text)
	return r.writePart()
}

// applyToolCall adds a Tool call the Model made to the reply.
func (r *assistantReader) applyToolCall(call *core.ToolCall) *core.RuntimeError {
	if call != nil {
		if err := r.grow(len(call.ID) + len(call.ToolID) + len(call.Arguments) + len(call.Signature)); err != nil {
			return err
		}
	}
	calls, callErr := appendToolCall(r.assistant.ToolCalls, call)
	if callErr != nil {
		return callErr
	}
	r.assistant.ToolCalls = calls
	return nil
}

// applyDone completes the reply with its stop reason, and its usage when the
// Done carries one.
func (r *assistantReader) applyDone(stop core.StopReason, usage core.Usage) {
	r.complete = true
	r.assistant.StopReason = stop
	if r.assistant.StopReason == "" {
		r.assistant.StopReason = core.StopReasonEndTurn
	}
	if usage.TotalTokens != 0 || usage.InputTokens != 0 || usage.OutputTokens != 0 {
		r.usage = usage
	}
}

// grow adds n bytes to the reply and refuses the event that would make the
// reply larger than CoreLimits.MaxMessageBytes. The event is not applied, so
// what is kept as the cut-off reply stays within the limit, and the caller
// stops reading and cancels the model call.
// [LIVENESS] a never-ending reply would grow in memory past MaxMessageBytes.
func (r *assistantReader) grow(n int) *core.RuntimeError {
	if limitExceededUint64(r.a.def.limits.MaxMessageBytes, r.size+uint64(n)) {
		err := runtimeError(core.CodeLimitExceeded, "ModelStream", "maximum Message bytes exceeded", nil)
		err.Details = map[string]string{"limit": limitMessageBytes}
		return err
	}
	r.size += uint64(n)
	return nil
}

// writePart stores the text received since the last part, once there is
// enough of it or it is old enough.
func (r *assistantReader) writePart() *core.RuntimeError {
	stored, failure := r.a.isDurable()
	if failure != nil || !stored {
		return failure
	}
	size := r.partText.Len() + r.partReasoning.Len()
	if size == 0 || (size < replyPartBytes && time.Since(r.partStarted) < replyPartEvery) {
		return nil
	}
	r.a.stage(ReplyPartKept{Header: NewHeader(r.a.def.id, r.runID, r.turn), MessageID: r.assistant.ID, Text: r.partText.String(), Reasoning: r.partReasoning.String()})
	r.resetPart()
	return r.a.flush(r.ctx)
}

// resetPart empties the pending part and restarts its clock.
func (r *assistantReader) resetPart() {
	r.partText.Reset()
	r.partReasoning.Reset()
	r.partStarted = time.Now()
}

// retried handles the Model's report that it sends the request again.
func (r *assistantReader) retried(retry core.ModelRetry) {
	a := r.a
	retried := ModelRetried{Header: NewHeader(a.def.id, r.runID, r.turn), Attempt: retry.Attempt, WaitMS: millis(retry.Wait), Error: retry.Error}
	if len(r.assistant.Parts) == 0 && len(r.assistant.ToolCalls) == 0 {
		// A retry before any output falls between steps: it gets a write of
		// its own.
		r.keepWriteErr(a.write(r.ctx, []Event{retried}))
		return
	}
	// The stream was cut after some output and the same request is sent
	// again. What was received is void: the text is kept as a log, as a
	// Cut-off reply the model never sees, and the new reply is a reply of its
	// own, so a reader that saw model_retried drops the old one.
	a.stage(retried)
	if partial := cutOffReply(r.assistant); partial.ID != "" && a.commitMessage(partial) == nil {
		a.stage(ReplyCutOff{Header: NewHeader(a.def.id, r.runID, r.turn), Message: partial.Clone(), Cause: core.CodeModelFailure})
	}
	r.assistant = core.Message{ID: core.MessageID(nextID("message")), RunID: r.runID, Role: core.RoleAssistant, Model: r.assistant.Model}
	r.usage = core.Usage{}
	r.size = 0
	r.resetPart()
	a.stage(ReplyStarted{Header: NewHeader(a.def.id, r.runID, r.turn), MessageID: r.assistant.ID})
	r.keepWriteErr(a.flush(r.ctx))
}

// keepWriteErr keeps the first failed write of a retry for read.
func (r *assistantReader) keepWriteErr(err *core.RuntimeError) {
	if r.writeErr == nil {
		r.writeErr = err
	}
}

// signReasoning attaches a reasoning artifact to the reasoning block the
// Model just finished. A block that streamed no deltas (redacted, or with its
// display omitted) finds the last reasoning Part already signed, and gets a
// Part of its own instead of overwriting that signature.
func signReasoning(parts []core.ContentPart, artifact []byte) []core.ContentPart {
	index := -1
	for i, part := range slices.Backward(parts) {
		if part.Kind == core.ContentKindReasoning {
			index = i
			break
		}
	}
	if index == -1 || len(parts[index].Signature) > 0 {
		parts = append(parts, core.ContentPart{Kind: core.ContentKindReasoning})
		index = len(parts) - 1
	}
	parts[index].Signature = slices.Clone(artifact)
	return parts
}

// appendToolCall adds a call the Model made to calls, as a copy. A call
// without an ID or a Tool, or with an ID already used, is a protocol failure.
func appendToolCall(calls []core.ToolCall, call *core.ToolCall) ([]core.ToolCall, *core.RuntimeError) {
	if call == nil || call.ID == "" || call.ToolID == "" {
		return nil, runtimeError(core.CodeModelProtocolFailure, "ModelStream", "invalid Tool Call", nil)
	}
	for _, existing := range calls {
		if existing.ID == call.ID {
			return nil, runtimeError(core.CodeModelProtocolFailure, "ModelStream", "duplicate Tool Call ID", nil)
		}
	}
	added := *call
	added.Arguments = slices.Clone(added.Arguments)
	added.Signature = slices.Clone(added.Signature)
	return append(calls, added), nil
}
