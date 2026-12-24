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
		WriteError(w, err)
		return
	}
	id := r.PathValue("id")
	h.personWrote(r.Context(), id)
	sent, err := h.sayFromPerson(r.Context(), id, request)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusAccepted, sent)
}

func validateMessage(m contract.Message) error {
	switch m.Kind {
	case "", contract.MessageSteer, contract.MessageFollowUp, contract.MessageInterrupt:
		return nil
	default:
		return models.ErrorOf(models.CodeInvalidArgument, "harness: unknown message kind "+m.Kind)
	}
}

// sayFromPerson hands a message to the Session: to the Run in flight, or to one
// of its own.
func (h *Harness) sayFromPerson(ctx context.Context, id string, m contract.Message) (contract.Sent, error) {
	own := contract.Prompt{RequestID: m.RequestID, Text: m.Text, Model: m.Model, Effort: m.Effort, Attachments: m.Attachments}
	if m.Kind != contract.MessageInterrupt && !h.isAdmitted(id) {
		// What a Run needs is checked before a file is kept.
		_, err := h.startRun(ctx, id, askedByPerson, own, nil)
		if !errors.Is(err, host.ErrBusy) {
			return contract.Sent{}, err
		}
	}
	body, err := h.queuedBody(ctx, id, m.Text)
	if err != nil {
		return contract.Sent{}, err
	}
	f, err := h.facts(ctx, id)
	if err != nil {
		return contract.Sent{}, err
	}
	attached, err := h.prepareAttachments(ctx, f.filesOf(id), m.Attachments)
	if err != nil {
		return contract.Sent{}, err
	}
	message := saying{by: askedByPerson, kind: host.MessageKind(m.Kind), text: contract.JoinAttachments(body, attached)}
	// An interrupt of a person is for the Run they see, and starts none.
	if m.Kind != contract.MessageInterrupt {
		own.Text, own.Attachments = contract.JoinAttachments(m.Text, attached), nil
		message.prompt = own
	}
	queuedID, started, err := h.say(ctx, id, message)
	if err != nil || started != nil {
		return contract.Sent{}, err
	}
	if f, _ := h.sessions.factsOf(id); f.humanStopped {
		h.keep(id, map[string]string{contract.SessionHumanStopped: ""})
	}
	return contract.Sent{MessageID: queuedID, Queued: true, Text: message.text}, nil
}

// queuedBody is the text of a message as a Run in flight takes it: a /remember
// is carried out by that Run, which was not started with it.
func (h *Harness) queuedBody(ctx context.Context, id, text string) (string, error) {
	note, isRemember := parseRememberSlash(text)
	if !isRemember {
		return text, nil
	}
	if err := h.queuedRemember(ctx, id); err != nil {
		return "", err
	}
	workspace, err := h.Workspace(models.SessionID(id))
	if err != nil {
		return "", err
	}
	return rememberMessage(text, note, workspace), nil
}

// withdraw answers DELETE RouteMessage.
func (h *Harness) withdraw(w http.ResponseWriter, r *http.Request) {
	message, err := h.runner.Withdraw(r.Context(), r.PathValue("id"), r.PathValue("message"))
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, contract.Withdrawn{Text: models.TextOf(message)})
}
