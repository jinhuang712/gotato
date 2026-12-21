package harness

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/fsname"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

const (
	scopeLockDir      = "locks"
	scopeLockDirMode  = 0o700
	scopeLockFileMode = 0o600
)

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
	ws := strings.TrimSpace(req.Workspace)
	// [CONTRACT] an empty body must never accidentally detach a Session's workspace.
	if req.Detach && ws != "" {
		return "", models.ErrorOf(models.CodeInvalidArgument, "harness: workspace and detach cannot both be set")
	}
	if !req.Detach && ws == "" {
		return "", models.ErrorOf(models.CodeInvalidArgument, "harness: workspace is required unless detach is true")
	}
	if req.Detach {
		return "", nil
	}
	return h.resolveWorkspace(ws)
}

func (h *Harness) applySessionWorkspace(ctx context.Context, id, target string) (contract.SessionInfo, error) {
	if h.isDraining() {
		return contract.SessionInfo{}, host.ErrDraining
	}
	unlockScope, err := h.lockSessionScope(id)
	if err != nil {
		return contract.SessionInfo{}, err
	}
	defer unlockScope()
	defer h.sessionLife.lock(id)()

	if h.isRunning(id) || h.isAdmitted(id) {
		return contract.SessionInfo{}, host.ErrBusy
	}
	h.settle(ctx, id)
	if _, err := h.factsForMutation(ctx, id); err != nil {
		return contract.SessionInfo{}, err
	}
	// [DATA-LOSS] preserve SessionVersions until the next Run computes and commits the scope transition delta.
	if err := h.writeMetadata(id, map[string]string{contract.SessionWorkspace: target}); err != nil {
		return contract.SessionInfo{}, err
	}
	h.setCachedWorkspace(id, target)
	h.hub.send(contract.NoticeSessions)
	return h.readSessionInfo(ctx, id)
}

func (h *Harness) setCachedWorkspace(id, target string) {
	h.mu.Lock()
	if f := h.sessions[id]; f != nil {
		f.workspace = target
	}
	h.mu.Unlock()
}

func (h *Harness) readSessionInfo(ctx context.Context, id string) (contract.SessionInfo, error) {
	rec, err := h.openRecord(ctx, id)
	if err != nil {
		return contract.SessionInfo{}, err
	}
	info := rec.Info()
	f := h.viewFacts(id, factsOfInfo(info))
	return h.sessionInfo(ctx, info, f, nil), nil
}

// setRunWorkspace pins workspace onto the active Run admission for id so
// sandbox tools and registry snapshots always resolve the exact same scope.
func (h *Harness) setRunWorkspace(id, workspace string) {
	h.mu.Lock()
	if admit := h.admissions[id]; admit != nil {
		admit.workspace = workspace
		admit.hasWorkspace = true
	}
	if f := h.sessions[id]; f != nil {
		f.workspace = workspace
	}
	h.mu.Unlock()
}

// pinnedRunWorkspace returns the workspace locked by id's active Run admission.
func (h *Harness) pinnedRunWorkspace(id string) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if admit := h.admissions[id]; admit != nil && admit.hasWorkspace {
		return admit.workspace, true
	}
	return "", false
}

// lockSessionScope serializes scope mutations and Run admission across both
// goroutines in this Daemon and peer local Daemons sharing DataDir.
func (h *Harness) lockSessionScope(id string) (func(), error) {
	unlockMem := h.scopeLocks.lock(id)
	if h.cfg.DataDir == "" {
		return sync.OnceFunc(unlockMem), nil
	}
	dir := filepath.Join(h.cfg.DataDir, scopeLockDir)
	if err := os.MkdirAll(dir, scopeLockDirMode); err != nil {
		unlockMem()
		return nil, fmt.Errorf("harness: create scope lock dir: %w", err)
	}
	path := filepath.Join(dir, "scope-"+fsname.Encode(id)+".lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, scopeLockFileMode)
	if err != nil {
		unlockMem()
		return nil, fmt.Errorf("harness: open scope lock: %w", err)
	}
	// [CONCURRENCY] OS flock covers the pre-Claim window across local peer Daemons sharing DataDir.
	if err := flockSessionLock(f); err != nil {
		_ = f.Close()
		unlockMem()
		return nil, fmt.Errorf("harness: acquire scope lock: %w", err)
	}
	return sync.OnceFunc(func() {
		_ = funlockSessionLock(f)
		_ = f.Close()
		unlockMem()
	}), nil
}
