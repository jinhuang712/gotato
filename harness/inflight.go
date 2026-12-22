package harness

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sync/atomic"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// This file marks which Run of each Session is in flight, from the
// reservation of a Run to its end.

// runAdmission tracks an admitted Run and any follow-on Runs that inherit its
// pins until the Runner releases the admission.
type runAdmission struct {
	launched     bool
	workspace    string
	hasWorkspace bool
	changed      chan struct{}
}

// isRunning reports whether a Run of the Session is in flight here.
func (h *Harness) isRunning(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, running := h.running[id]
	return running
}

// isAdmitted reports whether this Instance holds an active Run admission
// (including any follow-on Runs) for the Session.
func (h *Harness) isAdmitted(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, admitted := h.admissions[id]
	return admitted
}

// runningHere lists the Sessions with a Run in flight here, sorted. A Run that
// was stopped counts until its letter is written.
// [CONCURRENCY] another Daemon that starts the Session's next Run before that would write the letter too.
func (h *Harness) runningHere() []contract.RunningSession {
	h.mu.Lock()
	defer h.mu.Unlock()
	ids := slices.Collect(maps.Keys(h.running))
	ids = append(ids, slices.Collect(maps.Keys(h.admissions))...)
	for id, letter := range h.stops {
		select {
		case <-letter.done:
		default:
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	var running []contract.RunningSession
	for _, id := range slices.Compact(ids) {
		session := contract.RunningSession{ID: id}
		if f := h.sessions[id]; f != nil {
			session.Title = f.shownTitle()
		}
		running = append(running, session)
	}
	return running
}

// reserve marks a Run admission for the Session as in flight, or refuses it.
// When busy with an already-launched admission, it returns a channel closed
// when that admission changes state or releases.
func (h *Harness) reserve(id string) (wait <-chan struct{}, err error) {
	if h.runner.Draining() {
		return nil, host.ErrDraining
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.draining {
		return nil, host.ErrDraining
	}
	if admit, ok := h.admissions[id]; ok {
		if admit.launched {
			return admit.changed, host.ErrBusy
		}
		return nil, host.ErrBusy
	}
	if _, running := h.running[id]; running {
		return h.ended[id], host.ErrBusy
	}
	h.admissions[id] = &runAdmission{changed: make(chan struct{})}
	h.running[id] = ""
	h.ended[id] = make(chan struct{})
	h.runs.Add(1)
	return nil, nil
}

// reserveOrWait reserves a Run of the Session. When the active Run has already
// stored its run_ended, it waits for the admission to release or advance to a
// follow-on Run instead of spuriously returning busy.
func (h *Harness) reserveOrWait(ctx context.Context, id string) error {
	for {
		wait, err := h.reserve(id)
		if !errors.Is(err, host.ErrBusy) || wait == nil || !h.lastRunEnded(ctx, id) {
			return err
		}
		select {
		case <-wait:
		case <-ctx.Done():
			return fmt.Errorf("harness: wait for the last run: %w", ctx.Err())
		}
	}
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

// markLaunched marks the Session's reserved admission as handed to the Runner.
func (h *Harness) markLaunched(id string) {
	h.mu.Lock()
	if admit := h.admissions[id]; admit != nil {
		admit.launched = true
	}
	h.mu.Unlock()
}

// clearAdmission releases the Session's admission reservation and clears any
// orphaned running state whose run_ended event was skipped, then notifies waiters.
func (h *Harness) clearAdmission(id string) {
	h.mu.Lock()
	_, wasRunning := h.running[id]
	if wasRunning {
		h.clearRun(id)
	}
	cleared := h.clearAdmissionLocked(id)
	h.mu.Unlock()
	if cleared || wasRunning {
		h.hub.send(contract.NoticeSessions)
	}
}

func (h *Harness) clearAdmissionLocked(id string) bool {
	if admit, ok := h.admissions[id]; ok {
		close(admit.changed)
		delete(h.admissions, id)
		return true
	}
	return false
}

// unreserve gives back a reservation that no launch took over.
func (h *Harness) unreserve(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clearRun(id)
	h.clearAdmissionLocked(id)
	// [LIVENESS] the reservation counted an admission that will not run, and Close would wait for it.
	h.runs.Done()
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
	if admit := h.admissions[id]; admit != nil {
		admit.launched = true
		close(admit.changed)
		admit.changed = make(chan struct{})
	}
	h.mu.Unlock()
	h.moveStreams()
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

// clearRun forgets the Run of the Session in flight; the caller holds mu.
func (h *Harness) clearRun(id string) {
	delete(h.running, id)
	if ended, ok := h.ended[id]; ok {
		close(ended)
		delete(h.ended, id)
	}
}

// errQueueMissed signals that Runner.Send attempted a fallback Run while the
// Harness requested queue-only delivery to an active Run.
var errQueueMissed = errors.New("harness: no active run for queued message")

type (
	runLeaseKey  struct{}
	queueOnlyKey struct{}
)

// runLease passes the release of a launch's pins and its MCP run pin to the Runner.
type runLease struct {
	release func()
	pin     *mcpRunPin
	taken   atomic.Bool
}

func (l *runLease) take() (func(), bool) {
	// [CONCURRENCY] admission and launch cleanup can transfer the release only once.
	if !l.taken.CompareAndSwap(false, true) {
		return nil, false
	}
	return l.release, true
}

// runAdmitter enforces queue-only Send guards and transfers a launch's pins
// (including any Config.Admitter release) to the Runner's admission lifetime.
type runAdmitter struct{}

var _ host.Admitter = runAdmitter{}

// Admit checks queue-only guards and takes the launch lease under the Runner's
// table lock using only the context and an atomic operation.
func (runAdmitter) Admit(ctx context.Context, _ host.Admission, _ host.Load) (func(), error) {
	if _, ok := ctx.Value(queueOnlyKey{}).(bool); ok {
		return nil, errQueueMissed
	}
	if lease, ok := ctx.Value(runLeaseKey{}).(*runLease); ok {
		if release, ok := lease.take(); ok {
			return release, nil
		}
	}
	return nil, nil
}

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
	return formatRememberPrompt(note, ws), nil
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
