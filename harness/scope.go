package harness

import (
	"context"
	"net/http"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// scopeLeaseKey tracks the Instance holding an active Run/follow-on lease
// when multi-instance Daemons share a Store without a shared local DataDir.
const scopeLeaseKey = "scope_lease"

// setSessionWorkspace answers POST RouteSessionWorkspace, assigning, switching,
// or detaching a Session's bound folder or named Workspace between Runs.
func (h *Harness) setSessionWorkspace(w http.ResponseWriter, r *http.Request) {
	var request contract.SetSessionWorkspace
	if !decode(w, r, &request) {
		return
	}
	target, err := h.validateScopeChange(request)
	if err != nil {
		writeError(w, err)
		return
	}
	info, err := h.applySessionWorkspace(r.Context(), r.PathValue("id"), target)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (h *Harness) validateScopeChange(req contract.SetSessionWorkspace) (string, error) {
	blank := strings.TrimSpace(req.Workspace) == ""
	// [CONTRACT] an empty body must never accidentally detach a Session's workspace.
	if req.Detach && !blank {
		return "", models.ErrorOf(models.CodeInvalidArgument, "harness: workspace and detach cannot both be set")
	}
	if !req.Detach && blank {
		return "", models.ErrorOf(models.CodeInvalidArgument, "harness: workspace is required unless detach is true")
	}
	if req.Detach {
		return "", nil
	}
	return h.resolveWorkspace(req.Workspace)
}

func (h *Harness) applySessionWorkspace(ctx context.Context, id, target string) (contract.SessionInfo, error) {
	if h.isDraining() {
		return contract.SessionInfo{}, host.ErrDraining
	}
	// [CONCURRENCY] a Client sees run_ended before the Run's locks are released, so a change sent then waits and is not refused.
	if err := h.waitForEnding(ctx, id); err != nil {
		return contract.SessionInfo{}, err
	}
	unlockScope, err := h.tryLockSessionScope(id)
	if err != nil {
		return contract.SessionInfo{}, err
	}
	defer unlockScope()
	defer h.sessionLife.lock(id)()

	if h.isRunning(id) || h.isAdmitted(id) {
		return contract.SessionInfo{}, host.ErrBusy
	}
	if err := h.checkRemoteScopeBusy(ctx, id); err != nil {
		return contract.SessionInfo{}, err
	}
	h.settle(ctx, id)
	if _, err := h.factsForMutation(ctx, id); err != nil {
		return contract.SessionInfo{}, err
	}
	update := map[string]string{contract.SessionWorkspace: target}
	if h.usesStoreScopeLease() {
		update[scopeLeaseKey] = ""
	}
	// [DATA-LOSS] preserve SessionVersions until the next Run computes and commits the scope transition delta.
	if err := h.writeMetadata(id, update); err != nil {
		return contract.SessionInfo{}, err
	}
	h.setCachedWorkspace(id, target)
	h.hub.send(contract.NoticeSessions)
	return h.readSessionInfo(ctx, id)
}

func (h *Harness) usesStoreScopeLease() bool {
	return h.multiInstance() && h.cfg.DataDir == ""
}

func (h *Harness) checkRemoteScopeBusy(ctx context.Context, id string) error {
	if !h.multiInstance() {
		return nil
	}
	_, held, err := h.writerElsewhere(ctx, id, nil)
	if err != nil {
		return unknown(ctx, "who writes the session", err)
	}
	if held {
		return host.ErrBusy
	}
	if !h.usesStoreScopeLease() {
		return nil
	}
	rec, err := h.openRecord(ctx, id)
	if err != nil {
		return err
	}
	owner := rec.Info().Metadata[scopeLeaseKey]
	if owner == "" || owner == h.runner.Instance() {
		return nil
	}
	state, err := h.lookupInstanceState(ctx, owner, nil)
	if err != nil {
		// [CONCURRENCY] the Workspace would change under a Run that goes on there.
		return unknown(ctx, "whether the instance that ran the session is alive", err)
	}
	if state.Alive {
		return host.ErrBusy
	}
	return nil
}

func (h *Harness) clearStoreScopeLease(id string) {
	if !h.usesStoreScopeLease() {
		return
	}
	ctx, cancel := detachedPersistContext(h.ctx)
	defer cancel()
	rec, err := h.openRecord(ctx, id)
	if err != nil || rec.Info().Metadata[scopeLeaseKey] != h.runner.Instance() {
		return
	}
	_ = h.writeMetadata(id, map[string]string{scopeLeaseKey: ""})
}

func (h *Harness) setCachedWorkspace(id, target string) {
	h.sessions.update(id, func(f *facts) { f.workspace = target })
}

func (h *Harness) readSessionInfo(ctx context.Context, id string) (contract.SessionInfo, error) {
	rec, err := h.openRecord(ctx, id)
	if err != nil {
		return contract.SessionInfo{}, err
	}
	info := rec.Info()
	f := h.sessions.view(id, h.factsOfInfo(info))
	return h.sessionInfo(ctx, info, f, nil), nil
}

// setRunWorkspace pins workspace onto the active Run admission for id so
// sandbox tools and registry snapshots always resolve the exact same scope.
func (h *Harness) setRunWorkspace(id, workspace string) {
	h.ledger.withAdmission(id, func(admit *runAdmission) { admit.workspace, admit.hasWorkspace = workspace, true })
	// [CONCURRENCY] apart from the pin, which its Run reads first; no switch of the workspace comes in between, since the Run holds the Session's scope lock.
	h.setCachedWorkspace(id, workspace)
}

// pinnedRunWorkspace returns the workspace locked by id's active Run admission.
func (h *Harness) pinnedRunWorkspace(id string) (workspace string, pinned bool) {
	h.ledger.withAdmission(id, func(admit *runAdmission) { workspace, pinned = admit.workspace, admit.hasWorkspace })
	return workspace, pinned
}
