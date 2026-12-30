package http

import (
	"cmp"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/core"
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

// fromOf reads where a client's stream starts: after the Last-Event-ID that a
// browser's EventSource sends as it reconnects, or else the after parameter.
// The URL of an EventSource stays as it was opened, so the header is the later
// of the two. The epoch is the record_epoch parameter, or the Record-Epoch
// header.
func fromOf(r *http.Request) (host.StreamFrom, error) {
	var from host.StreamFrom
	raw := cmp.Or(strings.TrimSpace(r.Header.Get("Last-Event-ID")), strings.TrimSpace(r.URL.Query().Get("after")))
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
	out := h.newEventStream(w)
	defer out.end()
	out.start()
	// The first frame also sets the wait a browser uses after a lost
	// connection, spread at random for each client.
	start := streamStart{SessionID: sessionID, RecordEpoch: stream.RecordEpoch, After: from.After, Head: stream.Head}
	if err := out.sendWithRetry("stream", host.NewReconnect("").RetryAfterMS, start); err != nil {
		return nil
	}
	for {
		event, err := stream.Next(r.Context())
		switch {
		case r.Context().Err() != nil:
			return nil
		case err != nil:
			endOf(out, stream, err)
			return nil
		}
		send := out.event
		if event.Class() == core.EventClassStored && event.Head().Number < stream.Head {
			// The Record held what follows as the stream opened.
			send = out.eventBefore
		}
		if send(event) != nil {
			return nil
		}
	}
}

// endOf sends the last frame of a Session's stream that ended with err: advice
// to reconnect when that cures it, or the error. The stream is over, whether or
// not the client still reads it.
func endOf(out *eventStream, stream *host.SessionStream, err error) {
	if !errors.Is(err, io.EOF) {
		_ = out.send("error", failureOf(err, nil).body)
		return
	}
	if hint := stream.Reconnect(); hint != nil {
		_ = out.reconnect(hint)
	}
}
