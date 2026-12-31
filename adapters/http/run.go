package http

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// maxTimeoutMS is the largest timeout_ms whose millisecond-to-Duration
// conversion cannot overflow.
const maxTimeoutMS = int64(math.MaxInt64) / int64(time.Millisecond)

// runBody is the body of both run routes.
type runBody struct {
	Prompt   string `json:"prompt,omitempty"`
	Continue bool   `json:"continue,omitempty"`
	// TimeoutMS bounds the Run; it settles as deadline_exceeded.
	TimeoutMS int64 `json:"timeout_ms,omitempty"`
	// Agent binds the Session to a registered Agent for this Run and after;
	// it repairs a Session whose stored Agent is gone.
	Agent string `json:"agent,omitempty"`
}

// readRun reads what a run route asks of the Runner.
func (h *Handler) readRun(w http.ResponseWriter, r *http.Request) (host.RunRequest, error) {
	var in runBody
	if err := h.read(w, r, &in); err != nil {
		return host.RunRequest{}, err
	}
	if !in.Continue && strings.TrimSpace(in.Prompt) == "" {
		return host.RunRequest{}, refusal(models.CodeInvalidArgument, "prompt is required (or continue: true)")
	}
	// [CONTRACT] a timeout_ms that would overflow a Duration is refused, not read as another one.
	if in.TimeoutMS < 0 || in.TimeoutMS > maxTimeoutMS {
		return host.RunRequest{}, refusal(models.CodeInvalidArgument, "timeout_ms must be between 0 and %d", maxTimeoutMS)
	}
	return host.RunRequest{
		SessionID: r.PathValue("id"),
		Prompt:    in.Prompt,
		Continue:  in.Continue,
		Agent:     strings.TrimSpace(in.Agent),
		Timeout:   time.Duration(in.TimeoutMS) * time.Millisecond,
	}, nil
}

// noResult reports whether err leaves a client no Run to read: the Run was
// refused before it held its Session, which the Runner tells by an empty
// response, or it ran and its result was not kept. Any other failure of a Run
// is part of its result, which is answered whole.
func noResult(result host.RunResponse, err error) bool {
	return err != nil && (result.SessionID == "" || errors.Is(err, host.ErrNotPersisted))
}

// run runs the Session and answers when the Run settles.
func (h *Handler) run(w http.ResponseWriter, r *http.Request) error {
	request, err := h.readRun(w, r)
	if err != nil {
		return err
	}
	result, err := h.runner.Run(r.Context(), request)
	if noResult(result, err) {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

// runStream streams a Run's Events and ends with a "result" event that carries
// the RunResponse. When the drain stopped the Run, a "reconnect" event follows.
func (h *Handler) runStream(w http.ResponseWriter, r *http.Request) error {
	request, err := h.readRun(w, r)
	if err != nil {
		return err
	}
	out := h.newEventStream(w)
	defer out.end()
	// The stream answers 200 once the start of the Run and its prompt are stored. A
	// request that fails before that never gets there, and answers the status and
	// headers a run answers.
	result, err := h.runner.StreamRunAdmitted(r.Context(), request, out.start, out.event)
	failed := noResult(result, err)
	if failed && !out.started {
		return err
	}
	out.start()
	// A frame that cannot be written has no reader, and the Run is over.
	if failed {
		_ = out.send("error", failureOf(err, nil).body)
	} else {
		_ = out.send("result", result)
	}
	if result.Reconnect != nil {
		_ = out.reconnect(result.Reconnect)
	}
	return nil
}
