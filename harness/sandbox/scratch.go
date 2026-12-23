package sandbox

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/jinhuang712/gotato/harness/internal/sessiondir"
	"github.com/jinhuang712/gotato/models"
)

// scratchpad returns the folder of session under the scratch directory. It
// does not create it: the first command, background task or write that uses
// it does.
func (s *Sandbox) scratchpad(session models.SessionID) (string, error) {
	if s.cfg.ScratchDir == "" {
		return "", errors.New("sandbox: no scratch directory configured")
	}
	dir, err := s.scratch.Path(string(session))
	if err != nil {
		return "", fmt.Errorf("sandbox: %w", err)
	}
	return dir, nil
}

// MakeScratchpad returns the Scratchpad of session, and creates the folder
// when it is missing.
func (s *Sandbox) MakeScratchpad(session models.SessionID) (string, error) {
	if _, err := s.scratchpad(session); err != nil {
		return "", err
	}
	return s.scratch.Make(string(session))
}

// Forget stops the background tasks of session, waits for them, and removes
// its Scratchpad. A Session with neither is left as it is.
func (s *Sandbox) Forget(session models.SessionID) error {
	if s.backend.background != nil {
		if err := s.backend.background.ForgetSession(session); err != nil {
			// [DATA-LOSS] a task that could not be stopped still writes to the Scratchpad.
			return err
		}
	}
	if s.cfg.ScratchDir == "" {
		return nil
	}
	if err := s.scratch.Remove(string(session)); err != nil {
		return fmt.Errorf("sandbox: remove the Scratchpad of Session %s: %w", session, err)
	}
	return nil
}

// Sweep removes the Scratchpads of Sessions that no longer exist, and those
// nothing was written to for longer than maxAge, when it is above 0. The
// Scratchpad of a Session that is active, or runs a background task, stays.
// The Sessions there are, and those active, come from existing; without it
// every Session counts as there.
func (s *Sandbox) Sweep(existing func() (keep, active map[string]bool, err error), maxAge time.Duration) error {
	if s.cfg.ScratchDir == "" {
		return nil
	}
	err := s.scratch.Sweep(func() (func(dir string) bool, error) {
		var known, active map[string]bool
		if existing != nil {
			var err error
			if known, active, err = existing(); err != nil {
				return nil, fmt.Errorf("list the sessions: %w", err)
			}
		}
		// [DATA-LOSS] a running task or Run still writes to its Scratchpad, however old.
		spared := s.sessionsWithTasks()
		maps.Copy(spared, active)
		return s.keepScratchpads(known, spared, maxAge), nil
	})
	if err != nil {
		return fmt.Errorf("sandbox: sweep the scratchpads: %w", err)
	}
	return nil
}

// keepScratchpads returns which folders of the scratch directory a Sweep keeps.
// A nil known counts every Session as there.
func (s *Sandbox) keepScratchpads(known, spared map[string]bool, maxAge time.Duration) func(dir string) bool {
	knownNames, sparedNames := sessiondir.Names(known), sessiondir.Names(spared)
	return func(dir string) bool {
		name := filepath.Base(dir)
		switch {
		case sparedNames[name]:
			return true
		case known != nil && !knownNames[name]:
			return false
		}
		return maxAge <= 0 || s.now().Sub(lastWritten(dir)) <= maxAge
	}
}

// lastWritten returns the newest modification time of dir and of what is in
// it, without following a link out of it. A dir that is gone is new: there is
// nothing to remove.
func lastWritten(dir string) time.Time {
	info, err := os.Lstat(dir)
	if err != nil {
		return time.Now()
	}
	latest := info.ModTime()
	_ = filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, err := entry.Info(); err == nil && info.ModTime().After(latest) {
			latest = info.ModTime()
		}
		return nil
	})
	return latest
}

// sessionsWithTasks returns the Sessions that own a running background task.
func (s *Sandbox) sessionsWithTasks() map[string]bool {
	running := map[string]bool{}
	for _, t := range s.Tasks() {
		if t.Running {
			running[t.Session] = true
		}
	}
	return running
}
