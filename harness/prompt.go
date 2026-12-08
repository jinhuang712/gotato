package harness

import (
	"context"
	"errors"
	"fmt"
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

// isRunning reports whether a Run of the Session is in flight here.
func (h *Harness) isRunning(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, running := h.running[id]
	return running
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
	h.noteLostStop(ctx, id)
	if err := h.noteModelChange(ctx, id, f, model); err != nil {
		release()
		h.unreserve(id)
		return err
	}
	update := h.titleUpdate(id, p.Text)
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

// runStarted marks the Run as the one in flight of the Session: the Run a
// launch reserved for, or one the runtime started by itself with the messages
// a Run left queued. A run_started the watch reads after its Run ended marks
// nothing.
// [CONCURRENCY] the launch and the watch read the same Run in two streams, in either order.
func (h *Harness) runStarted(id string, run models.RunID) {
	h.mu.Lock()
	owner, ok := h.running[id]
	switch {
	case h.lastEnded[id] == run, ok && owner == run:
		h.mu.Unlock()
		return
	case !ok:
		h.ended[id] = make(chan struct{})
	}
	h.running[id] = run
	h.mu.Unlock()
	h.hub.send(contract.NoticeSessions)
}

// runEnded marks the Run of the Session as ended when it is the one in
// flight: a run_ended read late never clears the mark of the Run that followed
// it, nor of a launch that waits for its Run to start. An empty run is a
// launched Run that never started.
// [CONCURRENCY] the check of the Run in flight and its clear are one step under mu, so a late run_ended never clears the Run that followed.
func (h *Harness) runEnded(id string, run models.RunID) {
	h.mu.Lock()
	if run != "" {
		if h.lastEnded == nil {
			h.lastEnded = map[string]models.RunID{}
		}
		h.lastEnded[id] = run
	}
	if owner, ok := h.running[id]; ok && owner == run {
		h.clearRun(id)
	}
	h.mu.Unlock()
	h.hub.send(contract.NoticeSessions)
}

// orDefaultError is err, or fallback when err is nil.
func orDefaultError(err, fallback error) error {
	if err == nil {
		return fallback
	}
	return err
}

// reserve marks a Run of the Session as in flight, or refuses it.
func (h *Harness) reserve(id string) (ended <-chan struct{}, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.draining {
		return nil, host.ErrDraining
	}
	if _, running := h.running[id]; running {
		return h.ended[id], host.ErrBusy
	}
	h.running[id] = ""
	h.ended[id] = make(chan struct{})
	h.runs.Add(1)
	return nil, nil
}

// reserveOrWait reserves a Run of the Session. When the Run in flight has
// already stored its run_ended, it waits for that Run to let go instead of
// refusing: a Client that saw the end may send the next Prompt at once.
func (h *Harness) reserveOrWait(ctx context.Context, id string) error {
	ended, err := h.reserve(id)
	if !errors.Is(err, host.ErrBusy) || !h.lastRunEnded(ctx, id) {
		return err
	}
	select {
	case <-ended:
	case <-ctx.Done():
		return fmt.Errorf("harness: wait for the last run: %w", ctx.Err())
	}
	_, err = h.reserve(id)
	return err
}

// lastRunEnded reports whether the Session's Record, read through the
// Runner, says the last Run of the Session ended.
func (h *Harness) lastRunEnded(ctx context.Context, id string) bool {
	doc, err := h.runner.Record(ctx, id)
	if err != nil {
		return false
	}
	runs := doc.Runs
	return len(runs) > 0 && !runs[len(runs)-1].EndedAt.IsZero()
}

// unreserve gives back a reservation that no launch took over.
func (h *Harness) unreserve(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clearRun(id)
	// [LIVENESS] the reservation counted a goroutine that will not run, and Close would wait for it.
	h.runs.Done()
}

// clearRun forgets the Run of the Session in flight; the caller holds mu.
func (h *Harness) clearRun(id string) {
	delete(h.running, id)
	if ended, ok := h.ended[id]; ok {
		close(ended)
		delete(h.ended, id)
	}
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

// titleUpdate is the metadata a Run writes first: the title the Agent
// reported, or the first line of the first prompt when the Session has none.
func (h *Harness) titleUpdate(id, text string) map[string]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	f := h.sessions[id]
	switch {
	case f == nil:
		return nil
	case f.reported != "" && f.reported != f.title:
		return f.titleMetadata(f.reported)
	case f.title == "" && f.reported == "":
		return map[string]string{contract.SessionTitle: firstLine(text)}
	}
	return nil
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
		f.model, f.effort, f.ran, f.here = model, effort, true, true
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
