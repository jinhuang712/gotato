package harness

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/fsname"
)

const (
	schedulesFile    = "schedules.json"
	scheduleDirPerm  = 0o700
	scheduleFilePerm = 0o600
)

func loadScheduleFile(path string, now time.Time) map[string]*scheduleEntry {
	items := map[string]*scheduleEntry{}
	if path == "" {
		return items
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return items
	}
	var saved []*scheduleEntry
	if json.Unmarshal(raw, &saved) != nil {
		return items
	}
	changed := false
	for _, item := range saved {
		if item == nil || item.ID == "" {
			continue
		}
		if recoverScheduleEntry(item, now) {
			changed = true
		}
		items[item.ID] = item
	}
	if changed {
		_ = saveScheduleFile(path, items)
	}
	return items
}

func recoverScheduleEntry(item *scheduleEntry, now time.Time) bool {
	if !item.Enabled || item.NextRunAt.IsZero() || item.NextRunAt.After(now) {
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

// saveScheduleFile replaces the file as a whole. Its temporary file is its own,
// so another writer of the same path cannot rename or cut it halfway.
func saveScheduleFile(path string, items map[string]*scheduleEntry) error {
	if path == "" {
		return nil
	}
	list := make([]*scheduleEntry, 0, len(items))
	for _, item := range items {
		list = append(list, item)
	}
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), scheduleDirPerm); err != nil {
		return err
	}
	if err := fsname.WriteFileAtomic(path, raw, scheduleFilePerm); err != nil {
		return fmt.Errorf("harness: write %s: %w", path, err)
	}
	return nil
}
