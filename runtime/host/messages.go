package host

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"maps"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// MessageKind says where a message takes effect in a Run.
type MessageKind string

const (
	// MessageKindSteer is read on the Run's next model call, at the next Turn
	// boundary.
	MessageKindSteer MessageKind = "steer"
	// MessageKindFollowUp is picked up where the Run would otherwise settle, so
	// the same Run goes on.
	MessageKindFollowUp MessageKind = "follow_up"
	// MessageKindInterrupt cancels the model call in flight, lets a running tool
	// finish, and starts the next Turn of the same Run with the message.
	MessageKindInterrupt MessageKind = "interrupt"
)

// Valid reports whether k is one of the kinds above.
func (k MessageKind) Valid() bool {
	return k == MessageKindSteer || k == MessageKindFollowUp || k == MessageKindInterrupt
}

// source is k as the core calls it, by the same word.
func (k MessageKind) source() core.MessageSource { return core.MessageSource(k) }

// MessageRequest is one message for a Session.
type MessageRequest struct {
	SessionID string
	// Kind defaults to MessageKindSteer.
	Kind MessageKind
	Text string
	// Metadata is what you keep with the message, as RunRequest.PromptMetadata
	// is kept with a prompt.
	Metadata map[string]string
	// RequestID is the caller's own identifier of this request, echoed in
	// MessageResult.RequestID. When the message starts a Run it is recorded in
	// that Run's run_started Event, as RunRequest.RequestID is, also when an
	// earlier Run left the message. When a Run in flight takes the message, its
	// message_queued holds it beside the message's ID
	// (MessageResult.MessageID). Gotato does not deduplicate: a message sent
	// again with the same RequestID is a second message.
	RequestID string
	// QueueOnly refuses to start a new Run when no Run is in flight on this
	// Instance, returning ErrNoRun instead of running the message synchronously.
	// A Run running on another live Instance still answers not_writer.
	QueueOnly bool
}

// MessageResult says what became of a message.
type MessageResult struct {
	// RequestID echoes MessageRequest.RequestID.
	RequestID string `json:"request_id,omitempty"`
	SessionID string `json:"session_id"`
	// MessageID names the message in the Events that follow it
	// (message_queued, message_committed, message_dropped), when a Run in
	// flight here took it.
	MessageID string `json:"message_id,omitempty"`
	// Queued says a Run in flight on this Instance took the message. When it
	// is false, no Run was going: the message started a new Run, whose result
	// is Run. Run is nil when that Run was refused before it ran.
	Queued bool         `json:"queued"`
	Run    *RunResponse `json:"run,omitempty"`
}

// Send delivers a message to a Session.
//
//   - When a Run is going on this Instance, the message goes to its live
//     Session and takes effect at its own point (MessageKind), in this
//     process. The result is Queued, with the message's ID; the Events that
//     follow it are in the Session's stream.
//   - When a Run is going on another live Instance, the message is not run:
//     Send returns not_writer (NotRun, Retryable) with the writer's
//     advertised address, which WriterOf reads. Sending it there is the
//     caller's job, or the endpoint's when you turn forwarding on.
//   - When a Run has ended and not yet released the Session (run_ended is
//     emitted first), Send waits for the release, bounded by ctx, and then
//     acts as below: the message is not answered busy.
//   - When no Run is going, the message starts a new Run on this Instance,
//     which takes the Session over like any request, and Send returns when
//     that Run settles, as Run does. The result holds the Run's.
//
// A message Send reported as queued is never lost because its Run ended. If
// the Run does not take it before it settles, the Run's goroutine starts a
// following Run on the same Session and Instance with every message the Run
// left, in the order they were accepted (the first is its prompt, the rest
// wait in its queues; an Interrupt left over is a Steer). That Run holds the
// Session lock like a Run that waits for it, whatever the busy policy, and
// counts as the admitted Run, so a drain waits for it. Its result is not
// returned to anyone: it is in the Session's stream, the Instance's stream and
// the Record, and the message's ID is the one in its message_committed. The
// leftovers are dropped instead, with a message_dropped Event, only when the
// Run was stopped or canceled (run_ended), the Instance is draining
// (draining), or the Run's writer failed (writer_failed); a leftover that does
// not fit the next Run's queues says queue_full, and one whose following Run
// fails before its live Session takes it says run_failed (the store failed to
// open the Session, the Session was deleted, its Agent is gone, the writer was
// fenced). The following Run records the drop if it can still write and the
// message still waits. Otherwise it reports run_failed on the Instance's
// stream alone, and the next claim of the Session, on any Instance, records
// writer_gone. If another Instance has already claimed the Session and
// recorded writer_gone, this Instance discards its copy without delivering
// the message or recording a second drop.
func (r *Runner) Send(ctx context.Context, request MessageRequest) (MessageResult, error) {
	if request.Kind == "" {
		request.Kind = MessageKindSteer
	}
	if err := request.validate(); err != nil {
		return MessageResult{}, err
	}
	result := MessageResult{SessionID: request.SessionID, RequestID: request.RequestID}
	message := userMessage(request.Text, request.Metadata)
	message.ID = newMessageID()
	queued, waited, err := r.queueToLiveRun(ctx, request, message)
	if err != nil {
		return result, err
	}
	if queued {
		result.MessageID, result.Queued = string(message.ID), true
		return result, nil
	}
	if err := r.checkWriter(ctx, request.SessionID); err != nil {
		return result, err
	}
	if request.QueueOnly {
		// [CONTRACT] QueueOnly never starts a synchronous Run when the Session is idle.
		return result, ErrNoRun
	}
	queue := r.bounds.Queue
	if waited {
		// The Run before it has ended, so a message that waited for that is not refused.
		queue = QueuePolicyWait
	}
	run, err := r.execute(ctx, RunRequest{SessionID: request.SessionID, Prompt: request.Text, PromptMetadata: request.Metadata, RequestID: request.RequestID}, nil, queue)
	// A Run that was refused before it ran (a missing Session, a drain, a full
	// Instance) has no response to give: Run stays nil.
	if err == nil || run.SessionID != "" {
		result.Run = &run
	}
	return result, err
}

// Withdraw takes back a Steer or a FollowUp that Send reported as queued and
// that no Run took yet, and returns it, so a caller can change it and send it
// again. Its message_dropped says withdrawn. It fails with invalid_state when
// the message does not wait any more, and for an Interrupt, which takes effect
// as it is sent. For a Run on another live Instance it returns not_writer, as
// Send does.
func (r *Runner) Withdraw(ctx context.Context, sessionID, messageID string) (models.Message, error) {
	handle, err := r.runHere(ctx, sessionID)
	if err != nil {
		return models.Message{}, err
	}
	return handle.withdraw(models.MessageID(messageID))
}

// validate refuses a request no message can be made of.
func (request MessageRequest) validate() error {
	var problem string
	switch {
	case strings.TrimSpace(request.SessionID) == "":
		problem = "session ID is required"
	case !request.Kind.Valid():
		problem = "unknown message kind " + string(request.Kind)
	case strings.TrimSpace(request.Text) == "":
		problem = "message text is required"
	default:
		return refuseReserved(request.Metadata)
	}
	return notRunError(models.ErrorOf(models.CodeInvalidArgument, problem))
}

// userMessage is a user Message of text that keeps metadata.
func userMessage(text string, metadata map[string]string) models.Message {
	message := models.UserMessage(text)
	message.Parts[0].Metadata = maps.Clone(metadata)
	return message
}

// queueToLiveRun hands the message to the Run in flight on this Instance and
// reports whether a Run took it. When none did, no Run is going, and waited
// says the loop had to wait for a Run that was only ending to release the
// Session.
func (r *Runner) queueToLiveRun(ctx context.Context, request MessageRequest, message models.Message) (queued, waited bool, err error) {
	for {
		if queued, err := r.queueOnce(ctx, request, message); queued || err != nil {
			return queued, waited, err
		}
		// No Run takes the message now. A Run that has stopped taking
		// messages still holds the Session until it has saved and released
		// it: wait for that, then look again, so the message is never
		// answered busy for a Run that is only ending.
		ended, err := r.endingRun(ctx, request.SessionID)
		if err != nil {
			return false, waited, err
		}
		if !ended {
			return false, waited, nil
		}
		waited = true
		call(r.hooks.onSendRetry)
	}
}

// queueOnce hands the message to the Run in flight on this Instance, when
// there is one, and reports whether it took it.
func (r *Runner) queueOnce(ctx context.Context, request MessageRequest, message models.Message) (bool, error) {
	handle, err := r.liveRun(ctx, request.SessionID)
	if err != nil || handle == nil {
		return false, err
	}
	return sendToRun(ctx, handle, request, message)
}

// sendToRun hands the message to the live Session of the Run handle, and
// reports whether it took it. When the live Session has no Run to take it any
// more, it waits for the live Session to change and reports no error.
func sendToRun(ctx context.Context, handle *runHandle, request MessageRequest, message models.Message) (bool, error) {
	// [LIVENESS] the view is from before the message is offered: a change right after the refusal would else be missed, and the wait last until the end of a paused Run.
	changed := handle.view().changed
	err := handle.send(ctx, request, message)
	switch {
	case err == nil:
		return true, nil
	case !gone(err):
		return false, err
	case handle.view().live == nil:
		return false, nil
	}
	// The live Session refuses the message while it is still attached, such as an
	// Interrupt after the Run settled or before it begins: wait for that to change
	// instead of asking again at once.
	return false, awaitAny(ctx, changed)
}

// endingRun waits for a Run of the Session on this Instance that no longer
// takes messages, until it has released the Session or a Run takes messages
// again, bounded by ctx. It reports whether there was one.
func (r *Runner) endingRun(ctx context.Context, sessionID string) (bool, error) {
	handles := r.runs.Of(sessionID)
	if len(handles) == 0 {
		return false, nil
	}
	var changes []<-chan struct{}
	for _, handle := range handles {
		view := handle.view()
		if view.live != nil {
			// [LIVENESS] the Run that follows takes messages before the handle is over, which a paused one is not until its resume.
			return true, nil
		}
		changes = append(changes, view.changed)
	}
	return true, awaitAny(ctx, changes...)
}

func newMessageID() models.MessageID {
	var buf [8]byte
	// It never fails (crypto/rand.Read).
	_, _ = rand.Read(buf[:])
	return models.MessageID("message-" + hex.EncodeToString(buf[:]))
}
