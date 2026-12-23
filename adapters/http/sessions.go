package http

import (
	"bytes"
	"context"
	"net/http"
	"strconv"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

type createSessionRequest struct {
	Agent string `json:"agent,omitempty"`
	// Task is the name of a registered TaskSpec, never a TaskSpec value: a
	// definition reaches a service through its code or its store. It excludes
	// Agent.
	Task     string            `json:"task,omitempty"`
	ID       string            `json:"id,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

type compactRequest struct {
	// KeepMessages is how many recent Messages stay as they are; without it the
	// latest Run's Turns do.
	KeepMessages int `json:"keep_messages,omitempty"`
	// MinTokens skips a stretch since the last Checkpoint estimated below it.
	MinTokens int `json:"min_tokens,omitempty"`
}

func (h *Handler) createSession(w http.ResponseWriter, r *http.Request) error {
	var in createSessionRequest
	if err := h.read(w, r, &in); err != nil {
		return err
	}
	if err := checkSessionHeader(r, in.ID); err != nil {
		return err
	}
	// A key under "gotato." in the metadata is the Runner's, and a task with an
	// agent is no request: CreateSession refuses both.
	info, err := h.runner.CreateSession(r.Context(), host.CreateSessionRequest{Agent: in.Agent, Task: in.Task, ID: in.ID, Metadata: in.Metadata})
	if err != nil {
		return err
	}
	w.Header().Set(SessionIDHeader, info.ID)
	writeJSON(w, http.StatusCreated, h.summaryOf(r.Context(), info))
	return nil
}

// sessionSummary is the answer to a create or a fork: the Session's listing
// columns and its Record epoch, which a client keeps to resume a stream.
type sessionSummary struct {
	record.Info

	RecordEpoch string `json:"record_epoch"`
}

// summaryOf adds the Record's epoch to a Session's listing columns. The create
// calls return the columns alone, so the epoch is read from the Record just made;
// a read that fails leaves it empty, and the client reads it with the Session.
func (h *Handler) summaryOf(ctx context.Context, info record.Info) sessionSummary {
	summary := sessionSummary{Info: info}
	if doc, err := h.runner.Record(ctx, info.ID); err == nil {
		summary.RecordEpoch = doc.RecordEpoch
	}
	return summary
}

// listSessions answers one page of Sessions: {"sessions": [...], "next": "..."},
// with next left out after the last page. limit and cursor are the query
// parameters of store.ListQuery; the cursor is the previous page's next.
func (h *Handler) listSessions(w http.ResponseWriter, r *http.Request) error {
	var q store.ListQuery
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 0 {
			return refusal(models.CodeInvalidArgument, "limit must be a non-negative integer")
		}
		q.Limit = limit
	}
	q.Cursor = r.URL.Query().Get("cursor")
	page, err := h.runner.Sessions(r.Context(), q)
	if err != nil {
		return err
	}
	if page.Infos == nil {
		page.Infos = []record.Info{}
	}
	writeJSON(w, http.StatusOK, page)
	return nil
}

func (h *Handler) getSession(w http.ResponseWriter, r *http.Request) error {
	doc, err := h.runner.Record(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, doc)
	return nil
}

func (h *Handler) deleteSession(w http.ResponseWriter, r *http.Request) error {
	if err := h.runner.DeleteSession(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "deleted": true})
	return nil
}

func (h *Handler) fork(w http.ResponseWriter, r *http.Request) error {
	child, err := h.runner.Fork(r.Context(), host.ForkRequest{SessionID: r.PathValue("id")})
	if err != nil {
		return err
	}
	w.Header().Set(SessionIDHeader, child.ID)
	writeJSON(w, http.StatusCreated, h.summaryOf(r.Context(), child))
	return nil
}

// events answers the Session's stored Events, one JSON object to a line, all of
// them or those of the kind the query names.
func (h *Handler) events(w http.ResponseWriter, r *http.Request) error {
	events, err := h.runner.Events(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	kind := r.URL.Query().Get("kind")
	// The lines are made before the first is sent, so an Event that cannot be
	// encoded is a failure the client sees and not a shorter list.
	var lines bytes.Buffer
	for _, event := range events {
		if kind != "" && string(event.Kind()) != kind {
			continue
		}
		data, err := core.MarshalEvent(event)
		if err != nil {
			return err
		}
		lines.Write(data)
		lines.WriteByte('\n')
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	// The status is sent, so a client that went away can be told nothing more.
	_, _ = lines.WriteTo(w)
	return nil
}

func (h *Handler) contextReport(w http.ResponseWriter, r *http.Request) error {
	report, err := h.runner.Inspect(r.Context(), r.PathValue("id"), host.InspectConfig{})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, report)
	return nil
}

func (h *Handler) compact(w http.ResponseWriter, r *http.Request) error {
	var in compactRequest
	if err := h.read(w, r, &in); err != nil {
		return err
	}
	// [CONTRACT] a negative bound is refused, not read as compact everything.
	if in.KeepMessages < 0 || in.MinTokens < 0 {
		return refusal(models.CodeInvalidArgument, "keep_messages and min_tokens cannot be negative")
	}
	result, err := h.runner.Compact(r.Context(), r.PathValue("id"), compaction.CompactConfig{KeepMessages: in.KeepMessages, MinTokens: in.MinTokens})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}
