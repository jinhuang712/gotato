package core

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// replyPartEvery and replyPartBytes bound how much of a streaming reply a
// crash can lose: a ReplyPartKept is stored every second, or as soon as this
// many bytes have streamed, whichever is first.
const (
	replyPartEvery = time.Second
	replyPartBytes = 4096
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

// readAssistant streams the reply to the Turn's request, whose Message gets id,
// and returns it with its Usage. After the stream has started, a failure
// returns what was received as a cut-off reply together with the error.
func (t *turn) readAssistant(id models.MessageID) (models.Message, *models.RuntimeError) {
	r := t.run
	limits := r.s.def.limits
	ctx, cancel := boundedContext(r.ctx, limits.ModelCallDeadline)
	defer cancel()
	defer r.cutBy(cancel)()
	reader := &assistantReader{run: r, turn: t}
	reader.startReply(id, "")
	ctx = models.WithModelRetryReporter(ctx, reader.retried)
	stream, err := r.s.openStream(ctx, t.request.request)
	if err != nil {
		return models.Message{}, classifyModelError(r.ctx, ctx, limits.ModelCallDeadline, err)
	}
	if stream == nil {
		return models.Message{}, runtimeError(models.CodeModelFailure, "Model.Stream", "Model returned a nil stream", nil)
	}
	defer closeStream(stream)
	return reader.read(ctx, stream)
}

// cutBy makes cancel what an Interrupt calls while a model call is in flight,
// and calls it at once for an Interrupt that waits already. The function it
// returns ends that.
func (r *run) cutBy(cancel context.CancelFunc) (done func()) {
	set := func(cut context.CancelFunc) {
		r.s.run.mu.Lock()
		defer r.s.run.mu.Unlock()
		r.callCancel = cut
	}
	set(cancel)
	if r.s.inbox.interrupting() {
		cancel()
	}
	return func() { set(nil) }
}

// openStream calls Model.Stream; a panic in it is an error.
func (s *Session) openStream(ctx context.Context, request models.ModelRequest) (stream models.ModelStream, err error) {
	defer recoverPanic("Model", &err)
	return s.def.model.Stream(ctx, request)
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
	run  *run
	turn *turn
	// id is the ID of the reply's Message.
	id models.MessageID
	// reply builds the Message from the stream's events and stops a reply that
	// never ends before it is larger than Limits.MaxMessageBytes.
	reply *models.ReplyBuilder
	// calls is how many Tool calls the Model has made in the reply.
	calls int
	// A streaming reply is stored in parts, every second or every few KiB, so
	// a crash loses at most the last part of it. Without a store there is
	// nothing to lose.
	partText, partReasoning strings.Builder
	partPhase               models.TextPhase
	partCalls               int
	partStarted             time.Time
	// writeErr is the first failed write of a retry. The Model reports a retry
	// from inside Recv, which has no error of the Session's to return, so read
	// ends the reply with it.
	writeErr *models.RuntimeError
}

// read receives Model events until the stream completes, and returns the
// reply.
func (r *assistantReader) read(modelCtx context.Context, stream models.ModelStream) (models.Message, *models.RuntimeError) {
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
			return r.broken(classifyModelError(r.run.ctx, modelCtx, r.run.s.def.limits.ModelCallDeadline, recvErr))
		}
		if err := r.apply(modelEvent); err != nil {
			return r.broken(err)
		}
	}
	return openCalls(r.reply.Message()), nil
}

// broken ends a reply whose stream has started and failed: what was received
// is kept as a cut-off reply, so what the Model said is not lost.
func (r *assistantReader) broken(err *models.RuntimeError) (models.Message, *models.RuntimeError) {
	return openCalls(r.cutOff()), err
}

// cutOff is what is kept of a reply that broke off, with what it used. The
// Message has no ID when no text came.
func (r *assistantReader) cutOff() models.Message {
	partial := r.reply.CutOff()
	partial.Usage = r.reply.Message().Usage
	return partial
}

// apply adds one Model event to the reply, and sends and stores the text it
// adds.
func (r *assistantReader) apply(modelEvent models.ModelEvent) *models.RuntimeError {
	modelEvent = r.run.s.history.calls.own(modelEvent)
	if err := r.reply.Add(modelEvent); err != nil {
		return err
	}
	a, id, text, phase := r.run.s, r.id, modelEvent.Text, modelEvent.Phase
	switch modelEvent.Kind {
	case models.ModelEventKindTextDelta:
		if text != "" || phase != "" {
			a.send(TextDelta{Header: r.run.deltaHeader(), MessageID: id, Text: text, Phase: phase, AfterCalls: r.calls})
		}
	case models.ModelEventKindReasoningDelta:
		if text != "" {
			a.send(ReasoningDelta{Header: r.run.deltaHeader(), MessageID: id, Text: text, Phase: phase, AfterCalls: r.calls})
		}
	case models.ModelEventKindToolCallOpened:
		if call := modelEvent.ToolCall; call != nil {
			a.send(ToolCallOpened{Header: r.run.deltaHeader(), MessageID: id, CallID: call.ID, ToolID: call.ToolID})
		}
		return nil
	case models.ModelEventKindToolCall:
		r.calls++
		return nil
	default:
		return nil
	}
	return r.keepPart(modelEvent)
}

// keepPart adds the text of a delta to the pending part, after the part
// before it is stored when the delta has another phase or follows a Tool call.
func (r *assistantReader) keepPart(delta models.ModelEvent) *models.RuntimeError {
	if delta.Text == "" {
		return nil
	}
	if delta.Phase != r.partPhase || r.calls != r.partCalls {
		if err := r.writePart(0); err != nil {
			return err
		}
		r.partPhase, r.partCalls = delta.Phase, r.calls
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
	stored, failure := r.run.s.isDurable()
	if failure != nil || !stored {
		return failure
	}
	size := r.partText.Len() + r.partReasoning.Len()
	if size == 0 || (size < enough && time.Since(r.partStarted) < replyPartEvery) {
		return nil
	}
	r.run.s.stage(ReplyPartKept{Header: r.run.header(), MessageID: r.id, Text: r.partText.String(), Reasoning: r.partReasoning.String(), Phase: r.partPhase, AfterCalls: r.partCalls})
	r.resetPart()
	return r.run.flush()
}

// resetPart empties the pending part and restarts its clock.
func (r *assistantReader) resetPart() {
	r.partText.Reset()
	r.partReasoning.Reset()
	r.partStarted = time.Now()
}

// retried handles the Model's report that it sends the request again. What came
// of the reply is void, and what it used counts for the Turn like that of any
// other reply.
func (r *assistantReader) retried(retry models.ModelRetry) {
	s := r.run.s
	retried := ModelRetried{Header: r.run.header(), Attempt: retry.Attempt, WaitMS: millis(retry.Wait), Error: retry.Error}
	received, partial := r.reply.Message(), r.cutOff()
	r.turn.used(received.Usage)
	if len(received.Parts) == 0 && len(received.ToolCalls) == 0 {
		r.startReply(r.id, received.Model)
		// A retry before any output falls between steps: it gets a write of
		// its own.
		r.keepWriteErr(s.write(r.run.ctx, retried))
		return
	}
	// The stream was cut after some output and the same request is sent
	// again. What was received is void: the text is kept as a log, as a
	// Cut-off reply with no notice, which the model is not sent, and the new
	// reply is a reply of its own, so a reader that saw model_retried drops
	// the old one.
	s.stage(retried)
	// [LIMITATION] the void reply is kept as a log: one the Transcript refuses is lost, and the reply that replaces it goes on.
	if partial.ID != "" {
		_ = r.run.commit(partial, cutOffBy(models.CodeModelFailure))
	}
	r.startReply(newMessageID(), received.Model)
	s.stage(ReplyStarted{Header: r.run.header(), MessageID: r.id})
	r.keepWriteErr(r.run.flush())
}

// startReply begins the Message of a reply, with none of what came before.
func (r *assistantReader) startReply(id models.MessageID, model string) {
	r.id, r.calls = id, 0
	r.reply = models.NewReplyBuilder(models.Message{ID: id, RunID: r.run.id, Model: model}, r.run.s.def.limits.MaxMessageBytes)
	r.resetPart()
}

// keepWriteErr keeps the first failed write of a retry for read.
func (r *assistantReader) keepWriteErr(err *models.RuntimeError) {
	if r.writeErr == nil {
		r.writeErr = err
	}
}
