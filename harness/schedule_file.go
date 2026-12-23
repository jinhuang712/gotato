package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/filelock"
	"github.com/jinhuang712/gotato/harness/internal/fsname"
	"github.com/jinhuang712/gotato/models"
)

const (
	schedulesFile    = "schedules.json"
	scheduleLockFile = ".schedules.lock"
	scheduleDirPerm  = 0o700
	scheduleFilePerm = 0o600
)

// schedules are the schedules of a book by their ID.
type schedules map[string]*scheduleEntry

// due are the schedules to run at now, the longest due first.
func (items schedules) due(now time.Time) []*scheduleEntry {
	var due []*scheduleEntry
	for _, item := range items {
		if item.Enabled && !item.NextRunAt.IsZero() && !item.NextRunAt.After(now) {
			due = append(due, item)
		}
	}
	slices.SortFunc(due, func(a, b *scheduleEntry) int { return a.NextRunAt.Compare(b.NextRunAt) })
	return due
}

// scheduleBook holds the schedules in one file. Every Daemon on the data
// directory shares it, so a look reads the file, and a change reads it again
// under the lock of the file before it writes.
type scheduleBook struct {
	// path is empty for a Harness with no data directory, which keeps what the
	// file would hold in kept.
	path string
	mu   sync.Mutex
	kept []byte
}

// read returns the schedules as they are now. They are the caller's own.
func (b *scheduleBook) read() (schedules, error) {
	if b.path == "" {
		b.mu.Lock()
		defer b.mu.Unlock()
	}
	// [LIVENESS] the file is replaced as a whole, so a read needs no lock and does not wait for a Daemon that holds it.
	return b.load()
}

// load is read for a caller that holds mu, or that needs none.
func (b *scheduleBook) load() (schedules, error) {
	raw, err := b.kept, error(nil)
	if b.path != "" {
		raw, err = os.ReadFile(b.path)
	}
	items := schedules{}
	if errors.Is(err, fs.ErrNotExist) || err == nil && len(raw) == 0 {
		return items, nil
	}
	var saved []*scheduleEntry
	if err == nil {
		err = json.Unmarshal(raw, &saved)
	}
	if err != nil {
		failure := models.ErrorOf(models.CodeStoreFailure, "harness: "+schedulesFile+" cannot be read, so the schedules in it neither run nor change")
		failure.Cause, failure.NotRun = err, true
		return nil, failure
	}
	for _, item := range saved {
		if item != nil && item.ID != "" {
			items[item.ID] = item
		}
	}
	return items, nil
}

// change lets edit change the schedules, and saves them when it says that it
// did.
// [DATA-LOSS] edit is given what the file holds under its lock, so nothing another Daemon wrote is lost, and a file that cannot be read is left as it is.
func (b *scheduleBook) change(edit func(items schedules) (changed bool)) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.path != "" {
		dir := filepath.Dir(b.path)
		if err := os.MkdirAll(dir, scheduleDirPerm); err != nil {
			return err
		}
		release, err := filelock.Acquire(filepath.Join(dir, scheduleLockFile), scheduleFilePerm)
		if err != nil {
			return fmt.Errorf("harness: change the schedules: %w", err)
		}
		defer release()
	}
	items, err := b.load()
	if err != nil || !edit(items) {
		return err
	}
	return b.save(items)
}

// save replaces the file as a whole, so a reader sees it before or after. The
// caller holds mu.
func (b *scheduleBook) save(items schedules) error {
	list := make([]*scheduleEntry, 0, len(items))
	for _, item := range items {
		list = append(list, item)
	}
	slices.SortFunc(list, func(a, b *scheduleEntry) int { return a.CreatedAt.Compare(b.CreatedAt) })
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if b.path == "" {
		b.kept = raw
		return nil
	}
	if err := fsname.WriteFileAtomic(b.path, raw, scheduleFilePerm); err != nil {
		return fmt.Errorf("harness: write %s: %w", b.path, err)
	}
	return nil
}

// recover settles the schedules that came due while no Daemon ran.
func (b *scheduleBook) recover(now time.Time) error {
	settle := func(items schedules) (changed bool) {
		for _, item := range items {
			changed = recoverScheduleEntry(item, now) || changed
		}
		return changed
	}
	items, err := b.read()
	if err != nil || !settle(items) {
		return err
	}
	return b.change(settle)
}

func recoverScheduleEntry(item *scheduleEntry, now time.Time) bool {
	// A schedule that came due just now is not missed: this Daemon runs it, or one that still goes is about to.
	if !item.Enabled || item.NextRunAt.IsZero() || item.NextRunAt.After(now.Add(-maxScheduleWait)) {
		return false
	}
	// [DATA-LOSS] Never blindly replay missed one-shot schedules after downtime; advance recurring schedules to next future tick.
	if item.Kind == contract.ScheduleKindOnce {
		item.Enabled = false
		item.LastStatus = contract.CauseInterrupted
		item.NextRunAt = time.Time{}
		return true
	}
	advanceSchedule(item, now)
	return true
}
