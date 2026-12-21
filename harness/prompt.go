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

type runLeaseKey struct{}

// runLease passes the release of a launch's pins to the Runner.
type runLease struct {
	release func()
	taken   atomic.Bool
}

func (l *runLease) take() (func(), bool) {
	// [CONCURRENCY] admission and launch cleanup can transfer the release only once.
	if !l.taken.CompareAndSwap(false, true) {
		return nil, false
	}
	return l.release, true
}

// runAdmitter transfers a launch's pins to the Runner's admission lifetime.
type runAdmitter struct{}

var _ host.Admitter = runAdmitter{}

// Admit takes the release under the Runner's table lock using only the context and an atomic operation.
func (runAdmitter) Admit(ctx context.Context, _ host.Admission, _ host.Load) (func(), error) {
	if lease, ok := ctx.Value(runLeaseKey{}).(*runLease); ok {
		if release, ok := lease.take(); ok {
			return release, nil
		}
	}
	return nil, nil
}

// prompt answers POST RoutePrompt.
func (h *Harness) prompt(w http.ResponseWriter, r *http.Request) {
	var request contract.Prompt
	if !decodeMessage(w, r, &request) {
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
	if !decodeMessage(w, r, &request) {
		return
	}
	id := r.PathValue("id")
	if h.isRunning(id) {
		sent, err := h.queue(r.Context(), id, request)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, sent)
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
	if err := h.startRun(r.Context(), id, contract.Prompt{Text: request.Text, Attachments: request.Attachments}); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, contract.Sent{Queued: false})
}

// queue hands a message to the Run in flight.
func (h *Harness) queue(ctx context.Context, id string, m contract.Message) (contract.Sent, error) {
	f, err := h.facts(ctx, id)
	if err != nil {
		return contract.Sent{}, err
	}
	text, err := h.attach(ctx, id, f, m.Text, m.Attachments)
	if err != nil {
		return contract.Sent{}, err
	}
	result, err := h.runner.Send(h.ctx, host.MessageRequest{SessionID: id, Kind: host.MessageKind(m.Kind), Text: text})
	if err != nil {
		return contract.Sent{}, err
	}
	return contract.Sent{MessageID: result.MessageID, Queued: result.Queued, Text: text}, nil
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

// startRun starts a Run of the Session in a goroutine of the Harness and
// returns once it is admitted, or with the refusal.
func (h *Harness) startRun(ctx context.Context, id string, p contract.Prompt) error {
	// The MCP servers are pinned before the Run starts so none it may use closes under it.
	tools, hold := h.pinMCP()
	run, err := h.plan(ctx, id, p)
	if err != nil {
		hold()
		return err
	}
	if err := h.reserveOrWait(ctx, id); err != nil {
		hold()
		return err
	}
	pinned, err := h.pin(id, run.facts.workspace)
	if err != nil {
		hold()
		h.unreserve(id)
		return err
	}
	clearMCP := h.setMCPPin(id, tools)
	release := func() {
		clearMCP()
		pinned()
		hold()
	}
	versions, err := h.noteBefore(ctx, id, run.facts, run.model, run.prompt)
	if err != nil {
		release()
		h.unreserve(id)
		return err
	}
	update := h.titleUpdate(id, run.prompt.Text)
	if versions != "" {
		update[contract.SessionVersions] = versions
	}
	if run.facts.forked {
		update[contract.SessionForked] = ""
	}
	request := host.RunRequest{SessionID: id, RequestID: p.RequestID, Agent: run.agent, Prompt: run.prompt.Text, Update: update}
	if err := h.launch(request, release); err != nil {
		return err
	}
	h.admitted(id, run.model, run.effort, update)
	return nil
}

// plannedRun is what a Run is started with: the facts of its Session, the
// prompt with the lines of its files, and the model with its Agent.
type plannedRun struct {
	facts                facts
	prompt               contract.Prompt
	model, effort, agent string
}

// plan reads what a Run of p needs, or refuses it. It reserves nothing.
func (h *Harness) plan(ctx context.Context, id string, p contract.Prompt) (plannedRun, error) {
	if strings.TrimSpace(p.Text) == "" {
		return plannedRun{}, models.ErrorOf(models.CodeInvalidArgument, "harness: the prompt is blank")
	}
	setup := h.setup()
	if !h.keySet(setup) {
		return plannedRun{}, errNoKey
	}
	h.settle(ctx, id)
	f, err := h.reread(ctx, id)
	if err != nil {
		return plannedRun{}, err
	}
	model, effort, err := h.choose(setup, f, p)
	if err != nil {
		return plannedRun{}, err
	}
	agent, err := h.ensureProfile(model, effort)
	if err != nil {
		return plannedRun{}, err
	}
	if p.Text, err = h.attach(ctx, id, f, p.Text, p.Attachments); err != nil {
		return plannedRun{}, err
	}
	return plannedRun{facts: f, prompt: p, model: model, effort: effort, agent: agent}, nil
}

// launch runs request in a goroutine under the Harness's context, which no
// request cancels, and waits for its admission. The Run counts as ended at
// its run_ended, so a Prompt sent at once after it is not refused as busy. A
// Run the runtime starts by itself after it is followed through the watch
// (runStarted, runEnded).
func (h *Harness) launch(request host.RunRequest, release func()) error {
	lease := &runLease{release: release}
	runCtx := context.WithValue(h.ctx, runLeaseKey{}, lease)
	admitted := make(chan struct{})
	refused := make(chan error, 1)
	var once sync.Once
	var started atomic.Value
	end := func(run models.RunID) {
		once.Do(func() {
			h.runEnded(request.SessionID, run)
		})
	}
	go func() {
		defer h.runs.Done()
		defer func() {
			// [LIVENESS] a refusal before admission leaves the launch responsible for releasing the pins.
			if release, ok := lease.take(); ok {
				release()
			}
		}()
		called := false
		_, err := h.runner.StreamRunAdmitted(runCtx, request, func() {
			called = true
			h.markMCPAdmitted(request.SessionID)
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
	out := map[string]string{}
	f := h.sessions[id]
	if f == nil {
		return out
	}
	switch {
	case f.reported != "" && f.reported != f.title:
		out = f.titleMetadata(f.reported)
	case f.title == "" && f.reported == "":
		out[contract.SessionTitle] = firstLine(text)
	}
	if f.frozenMCPDirty {
		out[contract.SessionMCPTools] = marshalFrozenMCP(f.frozenMCP)
	}
	return out
}

// titleMore follows a first title that left part of its line out.
const titleMore = "…"

// firstLine is the first line of a message that holds anything, cut between
// two words to fit titleRunes, or at titleRunes when no space fits, with
// titleMore after it when anything was left out. A file is named in it
// as a person reads its mark, such as "Image 1".
func firstLine(message string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(contract.PlainMarks(contract.SplitAttachments(message))), "\n")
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
		f.model, f.effort, f.ran, f.forked = model, effort, true, false
		if versions, ok := update[contract.SessionVersions]; ok {
			f.versions = versions
		}
		if raw, ok := update[contract.SessionMCPTools]; ok && marshalFrozenMCP(f.frozenMCP) == raw {
			f.frozenMCPDirty = false
			f.mcpInStore = true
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
