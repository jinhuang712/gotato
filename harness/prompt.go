package harness

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// titleRunes is the most characters of a prompt a title takes.
const titleRunes = 60

// errNotRun stands for a refusal the Runner gave without an error.
var errNotRun = models.ErrorOf(models.CodeInternalInvariant, "harness: the run was not admitted")

// prompt answers POST RoutePrompt.
func (h *Harness) prompt(w http.ResponseWriter, r *http.Request) {
	var request contract.Prompt
	if !decode(w, r, &request) {
		return
	}
	if err := h.startRun(r.Context(), r.PathValue("id"), request); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, struct{}{})
}

// message answers POST RouteMessages.
func (h *Harness) message(w http.ResponseWriter, r *http.Request) {
	var request contract.Message
	if !decode(w, r, &request) {
		return
	}
	id := r.PathValue("id")
	if h.isRunning(id) {
		result, err := h.runner.Send(h.ctx, host.MessageRequest{SessionID: id, Kind: host.MessageKind(request.Kind), Text: request.Text})
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, contract.Sent{MessageID: result.MessageID, Queued: result.Queued})
		return
	}
	switch request.Kind {
	case contract.MessageInterrupt:
		writeError(w, host.ErrNoRun)
		return
	case "", contract.MessageSteer, contract.MessageFollowUp:
	default:
		writeError(w, models.ErrorOf(models.CodeInvalidArgument, "harness: unknown message kind "+request.Kind))
		return
	}
	if err := h.startRun(r.Context(), id, contract.Prompt{Text: request.Text}); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, contract.Sent{Queued: false})
}

// startRun starts a Run of the Session in a goroutine of the Harness and
// returns once it is admitted, or with the refusal.
func (h *Harness) startRun(ctx context.Context, id string, p contract.Prompt) error {
	if strings.TrimSpace(p.Text) == "" {
		return models.ErrorOf(models.CodeInvalidArgument, "harness: the prompt is blank")
	}
	setup := h.setup()
	if !h.keySet(setup) {
		return errNoKey
	}
	h.settle(ctx, id)
	f, err := h.facts(ctx, id)
	if err != nil {
		return err
	}
	model, effort, err := h.choose(setup, f, p)
	if err != nil {
		return err
	}
	agent, err := h.ensureProfile(model, effort)
	if err != nil {
		return err
	}
	if err := h.reserveOrWait(ctx, id); err != nil {
		return err
	}
	release, err := h.pin(id, f.workspace)
	if err != nil {
		h.unreserve(id)
		return err
	}
	versions, err := h.noteBefore(ctx, id, f, model, p)
	if err != nil {
		release()
		h.unreserve(id)
		return err
	}
	update := h.titleUpdate(id, p.Text)
	if versions != "" {
		update[contract.SessionVersions] = versions
	}
	if f.forked {
		update[contract.SessionForked] = ""
	}
	request := host.RunRequest{SessionID: id, Agent: agent, Prompt: p.Text, Update: update}
	if err := h.launch(request, release); err != nil {
		return err
	}
	h.admitted(id, model, effort, update)
	return nil
}

// launch runs request in a goroutine under the Harness's context, which no
// request cancels, and waits for its admission. The Run counts as ended at
// its run_ended, so a Prompt sent at once after it is not refused as busy. A
// Run the runtime starts by itself after it is followed through the watch
// (runStarted, runEnded).
func (h *Harness) launch(request host.RunRequest, release func()) error {
	admitted := make(chan struct{})
	refused := make(chan error, 1)
	var once sync.Once
	var started atomic.Value
	end := func(run models.RunID) {
		once.Do(func() {
			release()
			h.runEnded(request.SessionID, run)
		})
	}
	go func() {
		defer h.runs.Done()
		called := false
		_, err := h.runner.StreamRunAdmitted(h.ctx, request, func() {
			called = true
			close(admitted)
		}, func(event core.Event) error {
			switch e := event.(type) {
			case core.RunStarted:
				started.Store(e.RunID)
				h.runStarted(request.SessionID, e.RunID)
			case core.RunEnded:
				end(e.RunID)
			}
			return nil
		})
		if called {
			h.storeTitle(request.SessionID)
		}
		run, _ := started.Load().(models.RunID)
		end(run)
		if !called {
			refused <- orDefaultError(err, errNotRun)
		}
	}()
	select {
	case <-admitted:
		return nil
	case err := <-refused:
		return err
	}
}

// orDefaultError is err, or fallback when err is nil.
func orDefaultError(err, fallback error) error {
	if err == nil {
		return fallback
	}
	return err
}

// pin calls Config.Pin, and returns a release to call once.
func (h *Harness) pin(id, workspace string) (func(), error) {
	if h.cfg.Pin == nil {
		return func() {}, nil
	}
	release, err := h.cfg.Pin(models.SessionID(id), workspace)
	if err != nil {
		return nil, err
	}
	if release == nil {
		return func() {}, nil
	}
	return release, nil
}

// titleUpdate is the title a Run writes into the metadata first: the one the
// Agent reported, or the first line of the first prompt when the Session has
// none. It is empty, and never nil, when there is none to write.
func (h *Harness) titleUpdate(id, text string) map[string]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	f := h.sessions[id]
	switch {
	case f == nil:
	case f.reported != "" && f.reported != f.title:
		return f.titleMetadata(f.reported)
	case f.title == "" && f.reported == "":
		return map[string]string{contract.SessionTitle: firstLine(text)}
	}
	return map[string]string{}
}

// titleMore follows a first title that left part of its line out.
const titleMore = "…"

// firstLine is the first line of text that holds anything, cut between two
// words to fit titleRunes, or at titleRunes when no space fits, with
// titleMore after it when anything was left out.
func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimSpace(line)
	runes := []rune(line)
	if len(runes) <= titleRunes {
		return line
	}
	kept := string(runes[:titleRunes])
	if unicode.IsSpace(runes[titleRunes]) {
		return kept + titleMore
	}
	if i := strings.LastIndexFunc(kept, unicode.IsSpace); i > 0 {
		kept = strings.TrimRightFunc(kept[:i], unicode.IsSpace)
	}
	return kept + titleMore
}

// admitted remembers what an admitted Run changed, and tells the Clients.
func (h *Harness) admitted(id, model, effort string, update map[string]string) {
	h.mu.Lock()
	if f := h.sessions[id]; f != nil {
		f.model, f.effort, f.ran, f.here, f.forked = model, effort, true, true, false
		if versions, ok := update[contract.SessionVersions]; ok {
			f.versions = versions
		}
		if title, ok := update[contract.SessionTitle]; ok {
			f.title = title
			if f.reported == title {
				f.reported = ""
			}
		}
	}
	h.mu.Unlock()
	h.hub.send(contract.NoticeSessions)
}
