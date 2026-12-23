package http

import (
	"net/http"

	"github.com/jinhuang712/gotato/runtime/host"
)

// messageRequest is the body of POST /v1/sessions/{id}/messages.
type messageRequest struct {
	// Kind is steer (the default), follow_up or interrupt.
	Kind string `json:"kind,omitempty"`
	Text string `json:"text"`
}

// noticeRequest is the body of POST /v1/sessions/{id}/notices.
type noticeRequest struct {
	// Kind is your own short label; Gotato's own kinds are reserved.
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// message delivers a message to the Run in flight on this Instance (202), or,
// when no Run is going, starts a new Run with it and answers when that Run
// settles (200, as the run routes do).
func (h *Handler) message(w http.ResponseWriter, r *http.Request) error {
	var in messageRequest
	if err := h.read(w, r, &in); err != nil {
		return err
	}
	result, err := h.runner.Send(r.Context(), host.MessageRequest{
		SessionID: r.PathValue("id"),
		Kind:      host.MessageKind(in.Kind),
		Text:      in.Text,
	})
	if err != nil && (result.Run == nil || noResult(*result.Run, err)) {
		return err
	}
	status := http.StatusOK
	if result.Queued {
		status = http.StatusAccepted
	}
	writeJSON(w, status, result)
	return nil
}

// notice queues a notice for the Session's next model call (202). It starts no
// Run.
func (h *Handler) notice(w http.ResponseWriter, r *http.Request) error {
	var in noticeRequest
	if err := h.read(w, r, &in); err != nil {
		return err
	}
	result, err := h.runner.Notice(r.Context(), host.NoticeRequest{SessionID: r.PathValue("id"), Kind: in.Kind, Text: in.Text})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusAccepted, result)
	return nil
}

// abortSession asks the Run in flight to stop (202).
func (h *Handler) abortSession(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if err := h.runner.AbortSession(r.Context(), id); err != nil {
		return err
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"session_id": id, "status": "abort_requested"})
	return nil
}
