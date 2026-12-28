package harness

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jinhuang712/gotato/harness/internal/filelock"
	"github.com/jinhuang712/gotato/harness/internal/fsname"
	"github.com/jinhuang712/gotato/runtime/host"
)

const (
	scopeLockDir      = "locks"
	scopeLockDirMode  = 0o700
	scopeLockFileMode = 0o600
	// scopeLockPoll is how often a Run looks whether another Daemon let go of the
	// scope of its Session.
	scopeLockPoll = 10 * time.Millisecond
)

// lockScopeForChange claims the scope of a Session for a change of its workspace,
// and returns what gives it back. It fails with host.ErrBusy while a Run or
// another change has the scope, here or in another Daemon on the same DataDir.
func (h *Harness) lockScopeForChange(id string) (unlock func(), err error) {
	unlockHere, ok := h.sessions.tryClaimScope(id)
	if !ok {
		return nil, host.ErrBusy
	}
	unlock, err = h.lockScopeFile(id, unlockHere)
	if err == nil && unlock == nil {
		return nil, host.ErrBusy
	}
	return unlock, err
}

// lockScopeForRun claims the scope of a Session for its reserved Run, which holds
// it until the last Run that follows on is over. It waits its turn, or fails with
// host.ErrBusy when another Daemon has the scope and the policy is to reject.
func (h *Harness) lockScopeForRun(ctx context.Context, id string) (unlock func(), err error) {
	for {
		unlockHere, err := h.sessions.waitClaimScope(ctx, id)
		if err != nil {
			return nil, err
		}
		if unlock, err = h.lockScopeFile(id, unlockHere); err != nil || unlock != nil {
			return unlock, err
		}
		if h.cfg.Bounds.Queue == host.QueuePolicyReject {
			return nil, host.ErrBusy
		}
		if err := sleep(ctx, scopeLockPoll); err != nil {
			return nil, fmt.Errorf("harness: wait for scope lock: %w", err)
		}
	}
}

// lockScopeFile keeps the scope of a Session from the other Daemons on the same
// DataDir too, and returns what gives back both that and the claim here. With no
// error it returns nothing when another Daemon has the scope; the claim here is
// then given back, as it is with an error.
// [CONCURRENCY] a Run has the lock through the gaps between it and those that follow, so no other Daemon changes the workspace in one.
func (h *Harness) lockScopeFile(id string, unlockHere func()) (unlock func(), err error) {
	if h.cfg.DataDir == "" {
		return unlockHere, nil
	}
	unlockFile, err := h.tryLockFile("scope", id)
	if err != nil || unlockFile == nil {
		unlockHere()
		return nil, err
	}
	return func() {
		unlockFile()
		unlockHere()
	}, nil
}

// lockReport keeps the report of a helper from the other Daemons of the desk while
// this one gives it. It does not wait: with no error it returns nothing when
// another Daemon gives the report now.
func (h *Harness) lockReport(helper string) (unlock func(), err error) {
	if h.cfg.DataDir == "" || h.cfg.Peers == nil {
		return func() {}, nil
	}
	return h.tryLockFile("report", helper)
}

// tryLockFile takes the lock of a Session for what, which the Daemons on the same
// DataDir share. With no error it returns nothing when another one has it.
func (h *Harness) tryLockFile(what, id string) (unlock func(), err error) {
	dir := filepath.Join(h.cfg.DataDir, scopeLockDir)
	if err := os.MkdirAll(dir, scopeLockDirMode); err != nil {
		return nil, fmt.Errorf("harness: create %s lock dir: %w", what, err)
	}
	unlock, err = filelock.TryAcquire(filepath.Join(dir, what+"-"+fsname.Encode(id)+".lock"), scopeLockFileMode)
	if err != nil {
		return nil, fmt.Errorf("harness: take the %s lock: %w", what, err)
	}
	return unlock, nil
}
