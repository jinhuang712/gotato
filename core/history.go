package core

import (
	"encoding/json"
	"fmt"
	"math"

	"github.com/jinhuang712/gotato/models"
)

// limitMessageBytes is the Details["limit"] of the error for a Message over
// Limits.MaxMessageBytes.
const limitMessageBytes = "MaxMessageBytes"

// messageTooLarge is the refusal of a Message over Limits.MaxMessageBytes.
func messageTooLarge(operation, text string) *models.RuntimeError {
	failure := runtimeError(models.CodeLimitExceeded, operation, text, nil)
	failure.Details = map[string]string{"limit": limitMessageBytes}
	return failure
}

// isMessageTooLarge reports whether err is the refusal of a Message over
// Limits.MaxMessageBytes.
func isMessageTooLarge(err *models.RuntimeError) bool {
	return err != nil && err.Code == models.CodeLimitExceeded && err.Details["limit"] == limitMessageBytes
}

// oversizedResult is the failed Result that stands in for a Tool Result too
// large for one Message: the Tool ran (Executed stays true), and the Model
// reads why its output is not there.
func oversizedResult(result models.ToolResult, size int, limit uint64) models.ToolResult {
	text := fmt.Sprintf("tool result too large: %d bytes, limit %d bytes; the Tool ran, its output was not kept", size, limit)
	replacement := textResult(result.CallID, models.ToolResultStatusFailed, text)
	replacement.Executed = result.Executed
	return replacement
}

// sessionHistory is the Session's committed history: its Transcript, such as a
// record.Record, and the encoded size of what it holds. The Session goroutine
// is the Transcript's only writer during a Run, so the part has no lock. The
// size is tracked incrementally so a commit never re-encodes the history.
type sessionHistory struct {
	transcript Transcript
	// size is the encoded size of the Messages in the JSON array a Transcript
	// is bounded by, without its brackets.
	size uint64
	// calls are the Tool calls of the Transcript, with those that a compaction
	// took out of it since the Session was opened.
	calls callIDs
}

func newSessionHistory(transcript Transcript) sessionHistory {
	return sessionHistory{transcript: transcript, calls: callIDs{}}
}

// commit appends message to the Transcript, unless the Message, or the
// transcript with it, would pass limits.
func (h *sessionHistory) commit(limits Limits, message models.Message) *models.RuntimeError {
	encoded, err := json.Marshal(message)
	if err != nil {
		return runtimeError(models.CodeInternalInvariant, "commitMessage", "cannot encode Message", err)
	}
	length, failure := h.len()
	if failure != nil {
		return failure
	}
	// The transcript bound is tracked incrementally: one JSON array of n
	// elements costs the elements plus n-1 separators and two brackets.
	size := h.size + uint64(len(encoded))
	if length > 0 {
		size++
	}
	switch {
	case uint64(length) >= uint64(limits.MaxMessages):
		return runtimeError(models.CodeLimitExceeded, "commitMessage", "maximum Messages exceeded", nil)
	case uint64(len(encoded)) > limits.MaxMessageBytes:
		return messageTooLarge("commitMessage", "maximum Message bytes exceeded")
	case size+jsonBracketsBytes > limits.MaxTranscriptBytes:
		return runtimeError(models.CodeLimitExceeded, "commitMessage", "maximum transcript bytes exceeded", nil)
	}
	if err := h.appendGuarded(message.Clone()); err != nil {
		return runtimeError(models.CodeInternalInvariant, "commitMessage", PublicText(err, "cannot append to transcript"), err)
	}
	h.size = size
	h.calls.add(message)
	return nil
}

// unbounded are the limits of the closing results of a Run that failed: it may
// be ending on one of its own limits (see closeOpenCalls).
var unbounded = Limits{MaxMessages: math.MaxUint32, MaxMessageBytes: math.MaxUint64, MaxTranscriptBytes: math.MaxUint64}

// messageSize is the size of message as a commit writes it.
func messageSize(message models.Message) int {
	encoded, _ := json.Marshal(message)
	return len(encoded)
}

// measure recomputes the encoded transcript size once per Run so an externally
// mutated Transcript (a compacted or reloaded Session) is bounded correctly
// without re-encoding on every commit. It notes the Tool calls that such a
// Transcript brings.
func (h *sessionHistory) measure() *models.RuntimeError {
	messages, failure := h.messages()
	if failure != nil {
		return failure
	}
	// One at a time, so that a long history with its pictures is never encoded
	// whole. The Messages and the separators between them count; commit adds the
	// brackets.
	h.size = uint64(max(len(messages)-1, 0))
	for _, message := range messages {
		h.calls.add(message)
		encoded, err := json.Marshal(message)
		if err != nil {
			return runtimeError(models.CodeInternalInvariant, "Run", "cannot encode transcript", err)
		}
		h.size += uint64(len(encoded))
	}
	return nil
}

// controlSizeError is the refusal of a message that is to wait and that the
// commit at the boundary would refuse for its size, nil when it fits. It
// measures the message as the commit writes it, so with a Run ID, for whose
// length any new one will do.
// [CONTRACT] a queued Message that the commit would refuse for its size is refused where it arrives, not after the caller is told "queued".
func controlSizeError(limits Limits, message models.Message, operation string) error {
	message.RunID = models.RunID(nextID("run"))
	encoded, err := json.Marshal(message)
	if err != nil {
		return runtimeError(models.CodeInvalidArgument, operation, "cannot encode "+operation+" message", err)
	}
	if uint64(len(encoded)) > limits.MaxMessageBytes {
		return messageTooLarge(operation, "the message is too long")
	}
	return nil
}

// readTranscript runs one read of the Transcript (or a method it has beside
// Append); a panic in it fails the Run, with a code.
// [LIVENESS] a panic in the host's Transcript would end the Session goroutine and the process instead of failing the Run.
func readTranscript[T any](read func() T) (T, *models.RuntimeError) {
	value, err := hostValue("Transcript", read)
	if err != nil {
		return value, runtimeError(models.CodeInternalInvariant, "Transcript", PublicText(err, "Transcript failed"), err)
	}
	return value, nil
}

func (h *sessionHistory) len() (int, *models.RuntimeError) {
	return readTranscript(h.transcript.Len)
}

func (h *sessionHistory) messages() ([]models.Message, *models.RuntimeError) {
	return readTranscript(h.transcript.Messages)
}

// capabilities is the Transcript's declaration now, guarded. It is asked again
// where it can change, as Durable does for a Record that gets stored.
func (h *sessionHistory) capabilities() (Capabilities, *models.RuntimeError) {
	return readTranscript(h.transcript.Capabilities)
}

// appendGuarded appends to the Transcript; a panic in it is an error.
func (h *sessionHistory) appendGuarded(message models.Message) (err error) {
	defer recoverPanic("Transcript", &err)
	return h.transcript.Append(message)
}
