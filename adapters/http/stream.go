package http

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// streamStart is the first frame of a Session's stream: the Record's epoch for
// the client to keep, and where the stream starts and what the Record held.
type streamStart struct {
	SessionID   string `json:"session_id"`
	RecordEpoch string `json:"record_epoch"`
	After       uint64 `json:"after"`
	Head        uint64 `json:"head"`
}

// fromOf reads where a client's stream starts. The after parameter wins over
// the Last-Event-ID header that a browser's EventSource sends by itself; the
// epoch is the record_epoch parameter, or the Record-Epoch
// header.
func fromOf(r *http.Request) (host.StreamFrom, error) {
	var from host.StreamFrom
	raw := strings.TrimSpace(r.URL.Query().Get("after"))
	if raw == "" {
		raw = strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	}
	if raw != "" {
		after, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			return from, refusal(models.CodeInvalidArgument, "the position %q is not an Event number", raw)
		}
		from.After = after
	}
	from.RecordEpoch = strings.TrimSpace(r.URL.Query().Get("record_epoch"))
	if from.RecordEpoch == "" {
		from.RecordEpoch = strings.TrimSpace(r.Header.Get(RecordEpochHeader))
	}
	return from, nil
}

// sessionStream serves a Session's stream as server-sent events: every stored
// Event after a number, from the Record, and then the live ones across Runs.
// It answers with a status before it streams: 404 for a Session that does not
// exist, and 409 (cannot_resume, with the current record_epoch) when the
// client's epoch or number does not fit the Record. The first frame is
// "stream", with the epoch; each Event follows with its number as the id. A
// stream that ends for a reason a reconnect cures, such as a drain, ends with a
// "reconnect" frame; any other failure ends with an "error" frame.
func (h *Handler) sessionStream(w http.ResponseWriter, r *http.Request) error {
	from, err := fromOf(r)
	if err != nil {
		return err
	}
	sessionID := r.PathValue("id")
	stream, err := h.runner.StreamSession(r.Context(), sessionID, from)
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	w.Header().Set(RecordEpochHeader, stream.RecordEpoch)
	out := newEventStream(w)
	out.start()
	// The first frame also sets the wait a browser uses after a lost
	// connection, spread at random for each client.
	start := streamStart{SessionID: sessionID, RecordEpoch: stream.RecordEpoch, After: from.After, Head: stream.Head}
	if err := out.sendWithRetry("stream", host.NewReconnect("").RetryAfterMS, start); err != nil {
		return nil
	}
	for h.nextFrame(r.Context(), out, stream) {
	}
	return nil
}

// nextFrame waits for the stream's next Event, at most as long as the
// keep-alive, and sends the frame for what came. It reports whether the stream
// goes on.
func (h *Handler) nextFrame(ctx context.Context, out *eventStream, stream *host.SessionStream) bool {
	next, cancel := context.WithTimeout(ctx, h.keepAlive)
	defer cancel()
	event, err := stream.Next(next)
	switch {
	case err == nil:
		return out.event(event) == nil
	case ctx.Err() != nil:
		return false
	// [FAILURE-CLASS] only the timer of this call is a keep-alive; a store's own deadline error is a failure.
	case next.Err() != nil && errors.Is(err, context.DeadlineExceeded):
		return out.keepAlive() == nil
	case errors.Is(err, io.EOF):
		if hint := stream.Reconnect(); hint != nil {
			// The stream is over, whether or not the client still reads it.
			_ = out.reconnect(hint)
		}
		return false
	default:
		// The stream is over, whether or not the client still reads it.
		_ = out.send("error", failureOf(err).body)
		return false
	}
}
