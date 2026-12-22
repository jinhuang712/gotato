package core

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// replyBytes counts the text and the reasoning of a reply.
func replyBytes(message models.Message) (text, reasoning uint64) {
	for _, part := range message.Parts {
		switch part.Kind {
		case models.ContentKindText:
			text += uint64(len(part.Text))
		case models.ContentKindReasoning:
			reasoning += uint64(len(part.Text))
		}
	}
	return text, reasoning
}

// readAssistant streams one reply from the Model and returns it with its
// Usage. After the stream has started, a failure returns what was received as
// a cut-off reply together with the error.
func (a *Session) readAssistant(ctx context.Context, runID models.RunID, turn models.TurnNumber, assistantID models.MessageID, request models.ModelRequest) (models.Message, models.Usage, *models.RuntimeError) {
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
		a: a, ctx: ctx, runID: runID, turn: turn, id: assistantID,
		reply:       models.NewReplyBuilder(models.Message{ID: assistantID, RunID: runID}, a.def.limits.MaxMessageBytes),
		partStarted: time.Now(),
	}
	modelCtx = models.WithModelRetryReporter(modelCtx, reader.retried)
	stream, err := a.openStream(modelCtx, request)
	if err != nil {
		return models.Message{}, models.Usage{}, classifyModelError(err, ctx, modelCtx, a.def.limits.ModelCallDeadline)
	}
	if stream == nil {
		return models.Message{}, models.Usage{}, runtimeError(models.CodeModelFailure, "Model.Stream", "Model returned a nil stream", nil)
	}
	defer closeStream(stream)
	return reader.read(modelCtx, stream)
}

// openStream calls Model.Stream; a panic in it is an error.
func (a *Session) openStream(ctx context.Context, request models.ModelRequest) (stream models.ModelStream, err error) {
	defer recoverPanic("Model", &err)
	return a.def.model.Stream(ctx, request)
}

// closeStream closes a stream, and ignores its error and its panic.
// [LIVENESS] a Close that panics must not end the Run that already has its reply.
func closeStream(stream models.ModelStream) {
	_ = callHost("Model", stream.Close)
}

// receive calls ModelStream.Recv; a panic in it is an error.
func receive(ctx context.Context, stream models.ModelStream) (event models.ModelEvent, err error) {
	defer recoverPanic("Model", &err)
	return stream.Recv(ctx)
}

// assistantReader is the state of one reply while its stream is read: the
// Message built so far, with its Usage, and the text not yet stored as a part.
type assistantReader struct {
	a     *Session
	ctx   context.Context // the Run's, for writes; the stream has its own
	runID models.RunID
	turn  models.TurnNumber
	// id is the ID of the reply's Message.
	id models.MessageID
	// reply builds the Message from the stream's events and stops a reply that
	// never ends before it is larger than Limits.MaxMessageBytes.
	reply *models.ReplyBuilder
	// A streaming reply is stored in parts, every second or every few KiB, so
	// a crash loses at most the last part of it. Without a store there is
	// nothing to lose.
	partText, partReasoning strings.Builder
	partPhase               models.TextPhase
	partStarted             time.Time
	// writeErr is the first failed write of a retry. The Model reports a retry
	// from inside Recv, which has no error of the Session's to return, so read
	// ends the reply with it.
	writeErr *models.RuntimeError
}

// read receives Model events until the stream completes, and returns the
// reply.
func (r *assistantReader) read(modelCtx context.Context, stream models.ModelStream) (models.Message, models.Usage, *models.RuntimeError) {
	for !r.reply.Done() {
		modelEvent, recvErr := receive(modelCtx, stream)
		// [DATA-LOSS] a retry whose Events the Journal refused fails the Run, or the Run completes over a Record that lacks them.
		if r.writeErr != nil {
			return r.broken(r.writeErr)
		}
		if recvErr != nil {
			if errors.Is(recvErr, io.EOF) {
				return r.broken(runtimeError(models.CodeModelProtocolFailure, "ModelStream", "stream ended without completion", recvErr))
			}
			return r.broken(classifyModelError(recvErr, r.ctx, modelCtx, r.a.def.limits.ModelCallDeadline))
		}
		if err := r.apply(modelEvent); err != nil {
			return r.broken(err)
		}
	}
	assistant := openCalls(r.reply.Message())
	return assistant, assistant.Usage, nil
}

// broken ends a reply whose stream has started and failed: what was received
// is kept as a cut-off reply, so what the Model said is not lost.
func (r *assistantReader) broken(err *models.RuntimeError) (models.Message, models.Usage, *models.RuntimeError) {
	usage := r.reply.Message().Usage
	partial := openCalls(r.reply.CutOff())
	partial.Usage = usage
	return partial, usage, err
}

// apply adds one Model event to the reply, and sends and stores the text it
// adds.
func (r *assistantReader) apply(modelEvent models.ModelEvent) *models.RuntimeError {
	if err := r.reply.Add(modelEvent); err != nil {
		return err
	}
	a, id, text, phase := r.a, r.id, modelEvent.Text, modelEvent.Phase
	switch modelEvent.Kind {
	case models.ModelEventKindTextDelta:
		if text != "" || phase != "" {
			a.send(TextDelta{Header: a.deltaHeader(r.runID, r.turn), MessageID: id, Text: text, Phase: phase})
		}
	case models.ModelEventKindReasoningDelta:
		if text != "" {
			a.send(ReasoningDelta{Header: a.deltaHeader(r.runID, r.turn), MessageID: id, Text: text, Phase: phase})
		}
	case models.ModelEventKindToolCallOpened:
		if call := modelEvent.ToolCall; call != nil {
			a.send(ToolCallOpened{Header: a.deltaHeader(r.runID, r.turn), MessageID: id, CallID: call.ID, ToolID: call.ToolID})
		}
		return nil
	default:
		return nil
	}
	return r.keepPart(modelEvent)
}

// keepPart adds the text of a delta to the pending part, after the part
// before it is stored when the delta has another phase.
func (r *assistantReader) keepPart(delta models.ModelEvent) *models.RuntimeError {
	if delta.Text == "" {
		return nil
	}
	if delta.Phase != r.partPhase {
		if err := r.writePart(0); err != nil {
			return err
		}
		r.partPhase = delta.Phase
	}
	if delta.Kind == models.ModelEventKindTextDelta {
		r.partText.WriteString(delta.Text)
	} else {
		r.partReasoning.WriteString(delta.Text)
	}
	return r.writePart(replyPartBytes)
}

// writePart stores the text received since the last part, once there are
// enough bytes of it or it is old enough.
func (r *assistantReader) writePart(enough int) *models.RuntimeError {
	stored, failure := r.a.isDurable()
	if failure != nil || !stored {
		return failure
	}
	size := r.partText.Len() + r.partReasoning.Len()
	if size == 0 || (size < enough && time.Since(r.partStarted) < replyPartEvery) {
		return nil
	}
	r.a.stage(ReplyPartKept{Header: NewHeader(r.a.def.id, r.runID, r.turn), MessageID: r.id, Text: r.partText.String(), Reasoning: r.partReasoning.String(), Phase: r.partPhase})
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
func (r *assistantReader) retried(retry models.ModelRetry) {
	a := r.a
	retried := ModelRetried{Header: NewHeader(a.def.id, r.runID, r.turn), Attempt: retry.Attempt, WaitMS: millis(retry.Wait), Error: retry.Error}
	received := r.reply.Message()
	if len(received.Parts) == 0 && len(received.ToolCalls) == 0 {
		// A retry before any output falls between steps: it gets a write of
		// its own.
		r.keepWriteErr(a.write(r.ctx, []Event{retried}))
		return
	}
	// The stream was cut after some output and the same request is sent
	// again. What was received is void: the text is kept as a log, as a
	// Cut-off reply with no notice, which the model is not sent, and the new
	// reply is a reply of its own, so a reader that saw model_retried drops
	// the old one.
	a.stage(retried)
	if partial := r.reply.CutOff(); partial.ID != "" && a.commitMessage(partial) == nil {
		a.stage(ReplyCutOff{Header: NewHeader(a.def.id, r.runID, r.turn), Message: partial.Clone(), Cause: models.CodeModelFailure})
	}
	r.id = models.MessageID(nextID("message"))
	r.reply = models.NewReplyBuilder(models.Message{ID: r.id, RunID: r.runID, Model: received.Model}, a.def.limits.MaxMessageBytes)
	r.resetPart()
	a.stage(ReplyStarted{Header: NewHeader(a.def.id, r.runID, r.turn), MessageID: r.id})
	r.keepWriteErr(a.flush(r.ctx))
}

// keepWriteErr keeps the first failed write of a retry for read.
func (r *assistantReader) keepWriteErr(err *models.RuntimeError) {
	if r.writeErr == nil {
		r.writeErr = err
	}
}
