package harness

import (
	"context"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/wording"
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
	if h.refusesLocked(w, r, id) {
		return
	}
	h.personWrote(r.Context(), id)
	sent, err := h.sayFromPerson(r.Context(), id, request)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusAccepted, sent)
}

// refusesLocked answers a message to a locked Session with errLocked, and reports
// whether it did. Whoever delivers the message says when the Session cannot be read.
func (h *Harness) refusesLocked(w http.ResponseWriter, r *http.Request, id string) bool {
	f, err := h.facts(r.Context(), id)
	if err != nil || !f.takesNoMessages() {
		return false
	}
	WriteError(w, errLocked)
	return true
}

func validateMessage(m contract.Message) error {
	switch m.Kind {
	case "", contract.MessageSteer, contract.MessageFollowUp, contract.MessageInterrupt:
		return nil
	default:
		return notRun(models.ErrorOf(models.CodeInvalidArgument, "unknown message kind "+m.Kind))
	}
}

// sayFromPerson hands a message to the Session: to the Run in flight, or to one
// of its own.
func (h *Harness) sayFromPerson(ctx context.Context, id string, m contract.Message) (contract.Sent, error) {
	sent, err := h.say(ctx, id, saying{kind: host.MessageKind(m.Kind), spoken: byPerson(contract.Prompt{
		RequestID: m.RequestID, Text: m.Text, Model: m.Model, Effort: m.Effort, Attachments: m.Attachments})})
	if err != nil || sent.started != nil {
		return contract.Sent{}, err
	}
	if f, _ := h.sessions.factsOf(id); f.humanStopped {
		h.keep(id, map[string]string{contract.SessionHumanStopped: ""})
	}
	return contract.Sent{MessageID: sent.messageID, Queued: true}, nil
}

// queuedInstructions is what the model reads after a message that a Run in flight
// takes: a /remember is carried out by that Run, which was not started with it.
func (h *Harness) queuedInstructions(ctx context.Context, id string, p *spoken) (string, error) {
	note, isRemember := p.remembers()
	if !isRemember {
		return "", nil
	}
	if err := h.queuedRemember(ctx, id); err != nil {
		return "", err
	}
	workspace, err := h.Workspace(models.SessionID(id))
	if err != nil {
		return "", err
	}
	return rememberInstructions(note, workspace), nil
}

// withdraw answers DELETE RouteMessage.
func (h *Harness) withdraw(w http.ResponseWriter, r *http.Request) {
	message, err := h.runner.Withdraw(r.Context(), r.PathValue("id"), r.PathValue("message"))
	if err != nil {
		WriteError(w, err)
		return
	}
	said := wording.Read(message)
	WriteJSON(w, http.StatusOK, contract.Withdrawn{Text: said.Words, Attachments: said.Files})
}
