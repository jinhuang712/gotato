// Package schedule keeps the schedules of a data directory in one file, and says
// when each comes due.
package schedule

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
	"github.com/jinhuang712/gotato/harness/internal/atomicfile"
	"github.com/jinhuang712/gotato/harness/internal/filelock"
	"github.com/jinhuang712/gotato/models"
)

// File is the name of the file with the schedules in a data directory.
const File = "schedules.json"

const (
	lockFile = ".schedules.lock"
	dirPerm  = 0o700
	filePerm = 0o600
)

// Entry is a schedule as the file holds it.
type Entry struct {
	contract.ScheduleInfo

	CollabGroup string `json:"collab_group,omitempty"`
	SpawnDepth  int    `json:"spawn_depth,omitempty"`
	// MCPOff names the MCP servers that were off for the parent Session when it
	// made the schedule, or when it was deleted. A firing reads them once the
	// parent is gone.
	MCPOff []string `json:"mcp_off,omitempty"`
}

// Advance moves the schedule on from the time it came due to its next after now,
// and retires one that has none.
func (e *Entry) Advance(now time.Time) {
	timing, refusal := Parse(e.Kind, e.Expr)
	if refusal == "" {
		if next, ok := timing.Next(e.NextRunAt, now); ok {
			e.NextRunAt = next
			return
		}
	}
	e.Enabled, e.NextRunAt = false, time.Time{}
}

// settleMissed moves on a schedule that came due before since, when no Daemon
// ran, and reports whether it was one.
func (e *Entry) settleMissed(since, now time.Time) bool {
	if !e.Enabled || e.NextRunAt.IsZero() || e.NextRunAt.After(since) {
		return false
	}
	// [DATA-LOSS] a schedule that comes once is not run late, and says so; one that comes again waits for its next time.
	if e.Kind == contract.ScheduleKindOnce {
		e.LastStatus = contract.CauseInterrupted
	}
	e.Advance(now)
	return true
}

// Items are the schedules of a Book by their ID.
type Items map[string]*Entry

// Due are the schedules to run at now, the longest due first.
func (items Items) Due(now time.Time) []*Entry {
	var due []*Entry
	for _, item := range items {
		if item.Enabled && !item.NextRunAt.IsZero() && !item.NextRunAt.After(now) {
			due = append(due, item)
		}
	}
	slices.SortFunc(due, func(a, b *Entry) int { return a.NextRunAt.Compare(b.NextRunAt) })
	return due
}

// Book holds the schedules in one file. Every Daemon on the data
// directory shares it, so a look reads the file, and a change reads it again
// under the lock of the file before it writes.
type Book struct {
	// Path is the file, or empty to keep what it would hold in memory.
	Path string

	mu   sync.Mutex
	kept []byte
}

// Read returns the schedules as they are now. They are the caller's own.
func (b *Book) Read() (Items, error) {
	if b.Path == "" {
		b.mu.Lock()
		defer b.mu.Unlock()
	}
	// [LIVENESS] the file is replaced as a whole, so a read needs no lock and does not wait for a Daemon that holds it.
	return b.load()
}

// load is Read for a caller that holds mu, or that needs none.
func (b *Book) load() (Items, error) {
	raw, err := b.bytes()
	if err != nil {
		return nil, unreadable(err)
	}
	var saved []*Entry
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &saved); err != nil {
			return nil, unreadable(err)
		}
	}
	items := Items{}
	for _, item := range saved {
		if item != nil && item.ID != "" {
			items[item.ID] = item
		}
	}
	return items, nil
}

// bytes are what the file holds, or the memory of a Book without one, and none
// while no schedule was ever saved.
func (b *Book) bytes() ([]byte, error) {
	if b.Path == "" {
		return b.kept, nil
	}
	raw, err := os.ReadFile(b.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return raw, err
}

func unreadable(cause error) error {
	failure := models.ErrorOf(models.CodeStoreFailure, "harness: "+File+" cannot be read, so the schedules in it neither run nor change")
	failure.Cause, failure.NotRun = cause, true
	return failure
}

// Change lets edit change the schedules, and saves them when it says that it
// did.
// [DATA-LOSS] edit is given what the file holds under its lock, so nothing another Daemon wrote is lost, and a file that cannot be read is left as it is.
func (b *Book) Change(edit func(items Items) (changed bool)) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.Path != "" {
		dir := filepath.Dir(b.Path)
		if err := os.MkdirAll(dir, dirPerm); err != nil {
			return fmt.Errorf("harness: change the schedules: %w", err)
		}
		release, err := filelock.Acquire(filepath.Join(dir, lockFile), filePerm)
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
func (b *Book) save(items Items) error {
	list := make([]*Entry, 0, len(items))
	for _, item := range items {
		list = append(list, item)
	}
	slices.SortFunc(list, func(a, b *Entry) int { return a.CreatedAt.Compare(b.CreatedAt) })
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if b.Path == "" {
		b.kept = raw
		return nil
	}
	if err := atomicfile.Write(b.Path, raw, filePerm); err != nil {
		return fmt.Errorf("harness: write %s: %w", b.Path, err)
	}
	return nil
}

// SettleMissed settles the schedules that came due before since, while no Daemon
// ran.
func (b *Book) SettleMissed(since, now time.Time) error {
	settle := func(items Items) (changed bool) {
		for _, item := range items {
			changed = item.settleMissed(since, now) || changed
		}
		return changed
	}
	// The file is locked and written only when there is something to settle.
	items, err := b.Read()
	if err != nil || !settle(items) {
		return err
	}
	return b.Change(settle)
}
