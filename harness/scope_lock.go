package harness

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/harness/internal/fsname"
	"github.com/jinhuang712/gotato/runtime/host"
)

const (
	scopeLockDir      = "locks"
	scopeLockDirMode  = 0o700
	scopeLockFileMode = 0o600
	scopeLockPoll     = 10 * time.Millisecond
)

// tryLockSessionScope acquires non-blocking exclusive scope ownership for a
// workspace mutation, returning host.ErrBusy immediately if a Run (including a
// queued follow-on) or concurrent scope mutation is active in this Daemon or a
// peer Daemon sharing DataDir.
func (h *Harness) tryLockSessionScope(id string) (func(), error) {
	unlockMem, ok := h.tryClaimScopeMem(id)
	if !ok {
		return nil, host.ErrBusy
	}
	if h.cfg.DataDir == "" {
		return unlockMem, nil
	}
	f, acquired, err := h.tryAcquireScopeFile(id)
	if err != nil {
		unlockMem()
		return nil, err
	}
	if !acquired {
		unlockMem()
		return nil, host.ErrBusy
	}
	return sync.OnceFunc(func() {
		_ = funlockSessionLock(f)
		_ = f.Close()
		unlockMem()
	}), nil
}

// lockSessionScopeForRun acquires cross-Daemon scope ownership held across the
// full runLease lifetime (initial Run plus any queued follow-ons).
func (h *Harness) lockSessionScopeForRun(ctx context.Context, id string) (func(), error) {
	for {
		unlock, acquired, err := h.tryAcquireRunScope(ctx, id)
		if err != nil {
			return nil, err
		}
		if acquired {
			return unlock, nil
		}
		if h.cfg.Bounds.Queue == host.QueuePolicyReject {
			return nil, host.ErrBusy
		}
		if err := sleepCtx(ctx, scopeLockPoll); err != nil {
			return nil, fmt.Errorf("harness: wait for scope lock: %w", err)
		}
	}
}

func (h *Harness) tryAcquireRunScope(ctx context.Context, id string) (func(), bool, error) {
	unlockMem, err := h.waitClaimScopeMem(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if h.cfg.DataDir == "" {
		return unlockMem, true, nil
	}
	f, acquired, err := h.tryAcquireScopeFile(id)
	if err != nil || !acquired {
		unlockMem()
		return nil, false, err
	}
	return sync.OnceFunc(func() {
		_ = funlockSessionLock(f)
		_ = f.Close()
		unlockMem()
	}), true, nil
}

func (h *Harness) tryClaimScopeMem(id string) (func(), bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, running := h.running[id]; running {
		return nil, false
	}
	if _, admitted := h.admissions[id]; admitted {
		return nil, false
	}
	if _, busy := h.scopeBusy[id]; busy {
		return nil, false
	}
	return h.claimScopeMemLocked(id), true
}

func (h *Harness) waitClaimScopeMem(ctx context.Context, id string) (func(), error) {
	for {
		h.mu.Lock()
		ch, busy := h.scopeBusy[id]
		if !busy {
			unlock := h.claimScopeMemLocked(id)
			h.mu.Unlock()
			return unlock, nil
		}
		h.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, fmt.Errorf("harness: wait for scope mutation: %w", ctx.Err())
		}
	}
}

func (h *Harness) claimScopeMemLocked(id string) func() {
	if h.scopeBusy == nil {
		h.scopeBusy = map[string]chan struct{}{}
	}
	ch := make(chan struct{})
	h.scopeBusy[id] = ch
	return sync.OnceFunc(func() {
		h.mu.Lock()
		if h.scopeBusy[id] == ch {
			delete(h.scopeBusy, id)
		}
		h.mu.Unlock()
		close(ch)
	})
}

func (h *Harness) tryAcquireScopeFile(id string) (*os.File, bool, error) {
	dir := filepath.Join(h.cfg.DataDir, scopeLockDir)
	if err := os.MkdirAll(dir, scopeLockDirMode); err != nil {
		return nil, false, fmt.Errorf("harness: create scope lock dir: %w", err)
	}
	path := filepath.Join(dir, "scope-"+fsname.Encode(id)+".lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, scopeLockFileMode)
	if err != nil {
		return nil, false, fmt.Errorf("harness: open scope lock: %w", err)
	}
	// [CONCURRENCY] non-blocking OS flock held through runLease covers Run 1 and follow-on gaps across local Daemons.
	acquired, err := flockTrySessionLock(f)
	if err != nil || !acquired {
		_ = f.Close()
		return nil, false, err
	}
	return f, true, nil
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
