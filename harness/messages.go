package harness

import (
	"context"
	"errors"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// This file answers the messages a person sends to a Session: into the Run in
// flight, or as a Run of their own.

// message answers POST RouteMessages.
func (h *Harness) message(w http.ResponseWriter, r *http.Request) {
	var request contract.Message
	if !decodeMessage(w, r, &request) {
		return
	}
	if err := validateMessage(request); err != nil {
		writeError(w, err)
		return
	}
	id := r.PathValue("id")
	h.clearHumanTurnState(r.Context(), id)
	if h.isRunning(id) || h.isAdmitted(id) {
		sent, err := h.queueOrStart(r.Context(), id, request)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, sent)
		return
	}
	if request.Kind == contract.MessageInterrupt {
		writeError(w, host.ErrNoRun)
		return
	}
	if err := h.startRun(r.Context(), id, contract.Prompt{Text: request.Text, Attachments: request.Attachments}); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, contract.Sent{Queued: false})
}

func validateMessage(m contract.Message) error {
	switch m.Kind {
	case "", contract.MessageSteer, contract.MessageFollowUp, contract.MessageInterrupt:
		return nil
	default:
		return models.ErrorOf(models.CodeInvalidArgument, "harness: unknown message kind "+m.Kind)
	}
}

// queueOrStart queues m into the Run in flight without permitting Runner.Send
// to start an unmanaged fallback Run. If the Run ends before Send queues m,
// interrupts fail with host.ErrNoRun and steer/follow-up messages start a
// managed Run reusing the already-attached text.
func (h *Harness) queueOrStart(ctx context.Context, id string, m contract.Message) (contract.Sent, error) {
	queuedBody, err := h.resolveQueuedMessageBody(ctx, id, m.Text)
	if err != nil {
		return contract.Sent{}, err
	}
	f, err := h.facts(ctx, id)
	if err != nil {
		return contract.Sent{}, err
	}
	attached, err := h.prepareAttachments(ctx, id, f, m.Attachments)
	if err != nil {
		return contract.Sent{}, err
	}
	text := contract.JoinAttachments(queuedBody, attached)
	sendCtx := context.WithValue(ctx, queueOnlyKey{}, true)
	result, err := h.runner.Send(sendCtx, host.MessageRequest{SessionID: id, Kind: host.MessageKind(m.Kind), Text: text})
	if err == nil {
		return contract.Sent{MessageID: result.MessageID, Queued: result.Queued, Text: text}, nil
	}
	if !errors.Is(err, errQueueMissed) {
		return contract.Sent{}, err
	}
	if m.Kind == contract.MessageInterrupt {
		return contract.Sent{}, host.ErrNoRun
	}
	fallbackText := contract.JoinAttachments(m.Text, attached)
	if err := h.startRunWith(ctx, id, contract.Prompt{Text: fallbackText}, attachAlreadyDone); err != nil {
		return contract.Sent{}, err
	}
	return contract.Sent{Queued: false}, nil
}

func (h *Harness) resolveQueuedMessageBody(ctx context.Context, id, text string) (string, error) {
	note, isRem := parseRememberSlash(text)
	if !isRem {
		return text, nil
	}
	if err := h.validateQueuedRemember(id); err != nil {
		return "", err
	}
	ws, ok := h.pinnedRunWorkspace(id)
	if !ok {
		if f, err := h.facts(ctx, id); err == nil {
			ws = f.workspace
		}
	}
	return rememberMessage(text, note, ws), nil
}

func (h *Harness) validateQueuedRemember(id string) error {
	if !h.rememberEnabled() {
		return models.ErrorOf(models.CodeInvalidArgument, "harness: /remember is disabled; enable experimental.remember first")
	}
	if h.rememberFrozenState(id) != rememberStateOn {
		return errRememberUnavailableUntilCompacted()
	}
	return nil
}

// withdraw answers DELETE RouteMessage.
func (h *Harness) withdraw(w http.ResponseWriter, r *http.Request) {
	message, err := h.runner.Withdraw(r.Context(), r.PathValue("id"), r.PathValue("message"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, contract.Withdrawn{Text: models.TextOf(message)})
}
