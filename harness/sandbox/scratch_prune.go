package sandbox

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/internal/fsname"
)

// isSavedOutputName reports whether name is a saved bash output file written
// by output.save.
func isSavedOutputName(name string) bool {
	return strings.HasPrefix(name, "output-") && strings.HasSuffix(name, ".log")
}

// hasMatchingFile reports whether path already exists as a regular file of
// size bytes.
func hasMatchingFile(path string, size int64) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() == size
}

type savedOutputFile struct {
	path    string
	size    int64
	modTime time.Time
}

// pruneSavedOutputs evicts the oldest saved bash outputs in dir when their
// combined size exceeds budget, never removing keepPath or non-output files.
func pruneSavedOutputs(dir, keepPath string, budget int) {
	if budget <= 0 {
		return
	}
	files, total := listSavedOutputs(dir)
	if total <= int64(budget) {
		return
	}
	slices.SortFunc(files, func(a, b savedOutputFile) int {
		if c := a.modTime.Compare(b.modTime); c != 0 {
			return c
		}
		return cmp.Compare(a.path, b.path)
	})
	for _, f := range files {
		if total <= int64(budget) {
			return
		}
		if f.path == keepPath {
			continue
		}
		if err := os.Remove(f.path); err == nil {
			total -= f.size
		}
	}
}

func listSavedOutputs(dir string) ([]savedOutputFile, int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0
	}
	var files []savedOutputFile
	var total int64
	for _, entry := range entries {
		if entry.IsDir() || !isSavedOutputName(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, savedOutputFile{
			path:    filepath.Join(dir, entry.Name()),
			size:    info.Size(),
			modTime: info.ModTime(),
		})
		total += info.Size()
	}
	return files, total
}

// Sweep removes Scratchpad folders that are no longer needed: folders whose
// Session is absent from keep (orphans left after a deletion) and folders
// untouched for longer than maxAge. A folder whose Session is active (in
// active or running a background task) is never removed. existing is called
// after reading the scratch directory so a Scratchpad created concurrently for
// a new Session is never mistaken for an orphan.
func (s *Sandbox) Sweep(existing func() (keep, active map[string]bool, err error), maxAge time.Duration) error {
	if s.cfg.ScratchDir == "" {
		return nil
	}
	// [DATA-LOSS] read scratch folders before listing Sessions so a newly created Session's folder is not treated as an orphan.
	entries, err := os.ReadDir(s.cfg.ScratchDir)
	if errors.Is(err, fs.ErrNotExist) || len(entries) == 0 {
		return nil
	}
	if err != nil {
		return fmt.Errorf("sandbox: read scratch directory: %w", err)
	}
	var keep, running map[string]bool
	if existing != nil {
		keep, running, err = existing()
		if err != nil {
			return fmt.Errorf("sandbox: list existing sessions: %w", err)
		}
	}
	return s.sweepEntries(entries, keep, running, maxAge)
}

func (s *Sandbox) sweepEntries(entries []fs.DirEntry, keep, running map[string]bool, maxAge time.Duration) error {
	tasks := encodeFolderSet(s.runningTaskSessions())
	runningEncoded := encodeFolderSet(running)
	keepEncoded := encodeFolderSet(keep)
	now := s.currentTime()
	var errs []error
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || tasks[name] || runningEncoded[name] {
			continue
		}
		dir := filepath.Join(s.cfg.ScratchDir, name)
		if shouldSweepScratch(dir, name, keepEncoded, maxAge, now) {
			if rmErr := os.RemoveAll(dir); rmErr != nil {
				errs = append(errs, fmt.Errorf("sandbox: remove scratchpad %s: %w", name, rmErr))
			}
		}
	}
	return errors.Join(errs...)
}

func encodeFolderSet(ids map[string]bool) map[string]bool {
	if ids == nil {
		return nil
	}
	out := make(map[string]bool, len(ids))
	for id, ok := range ids {
		if ok {
			out[fsname.Encode(id)] = true
		}
	}
	return out
}

func shouldSweepScratch(dir, name string, keep map[string]bool, maxAge time.Duration, now time.Time) bool {
	if keep != nil && !keep[name] {
		return true
	}
	if maxAge <= 0 {
		return false
	}
	latest, ok := latestModTime(dir)
	return ok && now.Sub(latest) > maxAge
}

// latestModTime returns the newest modification time of dir or any file inside
// it, without following symbolic links out of the Scratchpad.
func latestModTime(dir string) (time.Time, bool) {
	info, err := os.Lstat(dir)
	if err != nil {
		return time.Time{}, false
	}
	latest := info.ModTime()
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if fi, err := d.Info(); err == nil && fi.ModTime().After(latest) {
			latest = fi.ModTime()
		}
		return nil
	})
	return latest, true
}

// runningTaskSessions returns the Session IDs that currently own a running
// background task.
// [LIVENESS] never remove the Scratchpad of a Session with a running background task.
func (s *Sandbox) runningTaskSessions() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	active := map[string]bool{}
	for _, t := range s.tasks {
		if t.info.Running {
			active[string(t.info.Session)] = true
		}
	}
	return active
}

func (s *Sandbox) currentTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}
