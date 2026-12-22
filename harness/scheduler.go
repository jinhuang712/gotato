package harness

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const (
	schedulesFile       = "schedules.json"
	minScheduleInterval = time.Second
	maxAfterDelay       = 30 * 24 * time.Hour
	scheduleIDBytes     = 4
	scheduleDirPerm     = 0o700
	scheduleFilePerm    = 0o600
)

var errNoSchedule = models.ErrorOf(models.CodeNotFound, "harness: no such schedule")

type scheduleEntry struct {
	contract.ScheduleInfo
	CollabGroup string `json:"collab_group,omitempty"`
	SpawnDepth  int    `json:"spawn_depth,omitempty"`
	// MCPOff names the MCP servers that were off for the parent Session when it
	// made the schedule, or when it was deleted. A firing reads them once the
	// parent is gone.
	MCPOff  []string `json:"mcp_off,omitempty"`
	running bool
}

type scheduler struct {
	h     *Harness
	path  string
	mu    sync.Mutex
	items map[string]*scheduleEntry
	wake  chan struct{}
}

func newScheduler(h *Harness) *scheduler {
	var path string
	if h.cfg.DataDir != "" {
		path = filepath.Join(h.cfg.DataDir, schedulesFile)
	}
	s := &scheduler{
		h:     h,
		path:  path,
		items: map[string]*scheduleEntry{},
		wake:  make(chan struct{}, 1),
	}
	s.items = loadScheduleFile(path, h.now())
	return s
}

func (s *scheduler) start() {
	s.h.orch.wg.Go(s.loop)
}

func (s *scheduler) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *scheduler) activeCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, item := range s.items {
		if item.Enabled || item.running {
			n++
		}
	}
	return n
}

func (s *scheduler) list() []contract.ScheduleInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]contract.ScheduleInfo, 0, len(s.items))
	for _, item := range s.items {
		out = append(out, item.ScheduleInfo)
	}
	slices.SortFunc(out, func(a, b contract.ScheduleInfo) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out
}

func (s *scheduler) add(entry *scheduleEntry) (contract.ScheduleInfo, error) {
	id, err := newScheduleID()
	if err != nil {
		return contract.ScheduleInfo{}, err
	}
	entry.ID = id
	entry.CreatedAt = s.h.now()
	entry.Enabled = true

	s.mu.Lock()
	s.items[id] = entry
	err = saveScheduleFile(s.path, s.items)
	if err != nil {
		delete(s.items, id)
	}
	s.mu.Unlock()
	if err != nil {
		return contract.ScheduleInfo{}, err
	}
	s.poke()
	s.h.hub.send(contract.NoticeSchedules)
	return entry.ScheduleInfo, nil
}

func (s *scheduler) cancel(id string) error {
	s.mu.Lock()
	prev, ok := s.items[id]
	if !ok {
		s.mu.Unlock()
		return errNoSchedule
	}
	delete(s.items, id)
	err := saveScheduleFile(s.path, s.items)
	if err != nil {
		s.items[id] = prev
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.poke()
	s.h.hub.send(contract.NoticeSchedules)
	return nil
}

func (s *scheduler) cancelForParent(parentID string) {
	s.mu.Lock()
	changed := false
	for id, item := range s.items {
		if item.ParentSession == parentID && item.Mode == contract.SpawnModeNotify {
			delete(s.items, id)
			changed = true
		}
	}
	if changed {
		_ = saveScheduleFile(s.path, s.items)
	}
	s.mu.Unlock()
	if changed {
		s.poke()
		s.h.hub.send(contract.NoticeSchedules)
	}
}

// keepMCPOff gives the schedules that outlive the Session parentID the MCP
// servers that are off for it. No Client sees them, so it sends no notice.
func (s *scheduler) keepMCPOff(parentID string, off []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, item := range s.items {
		if item.ParentSession != parentID || item.Mode == contract.SpawnModeNotify || slices.Equal(item.MCPOff, off) {
			continue
		}
		item.MCPOff = slices.Clone(off)
		changed = true
	}
	if changed {
		_ = saveScheduleFile(s.path, s.items)
	}
}

// keptMCPOff is what the schedule that entry is a copy of has as off now, or
// what entry has when that schedule is gone.
func (s *scheduler) keptMCPOff(entry scheduleEntry) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if item := s.items[entry.ID]; item != nil {
		return slices.Clone(item.MCPOff)
	}
	return slices.Clone(entry.MCPOff)
}

func (s *scheduler) loop() {
	for {
		due, wait := s.collectDue()
		for _, entry := range due {
			s.fire(entry)
		}
		if !s.waitForNext(wait) {
			return
		}
	}
}

func (s *scheduler) waitForNext(wait time.Duration) bool {
	if s.h.ctx.Err() != nil {
		return false
	}
	if wait <= 0 {
		select {
		case <-s.h.ctx.Done():
			return false
		case <-s.wake:
			return true
		}
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-s.h.ctx.Done():
		return false
	case <-s.wake:
		return true
	case <-timer.C:
		return true
	}
}

func (s *scheduler) collectDue() (due []scheduleEntry, wait time.Duration) {
	now := s.h.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	var earliest time.Time
	changed := false
	for _, item := range s.items {
		if !item.Enabled || item.NextRunAt.IsZero() {
			continue
		}
		if entry, fire, updated := checkDueEntry(item, now); updated {
			changed = true
			if fire {
				due = append(due, entry)
			}
		}
		earliest = earlierTime(earliest, item)
	}
	if changed {
		_ = saveScheduleFile(s.path, s.items)
	}
	if !earliest.IsZero() {
		wait = max(earliest.Sub(now), time.Millisecond)
	}
	return due, wait
}

func (s *scheduler) fire(entry scheduleEntry) {
	s.h.orch.wg.Go(func() {
		defer s.finishFire(entry.ID)
		if s.h.isDraining() {
			return
		}
		s.h.runScheduled(entry)
	})
}

func (s *scheduler) finishFire(id string) {
	s.mu.Lock()
	if item := s.items[id]; item != nil {
		item.running = false
		_ = saveScheduleFile(s.path, s.items)
	}
	s.mu.Unlock()
	s.h.hub.send(contract.NoticeSchedules)
}

func (s *scheduler) recordOutcome(id, sessionID, status string) {
	s.mu.Lock()
	if item := s.items[id]; item != nil {
		item.LastSessionID = sessionID
		item.LastStatus = status
		_ = saveScheduleFile(s.path, s.items)
	}
	s.mu.Unlock()
	s.h.hub.send(contract.NoticeSchedules)
}

func checkDueEntry(item *scheduleEntry, now time.Time) (entry scheduleEntry, fire, updated bool) {
	if item.NextRunAt.After(now) {
		return scheduleEntry{}, false, false
	}
	if !item.running {
		item.running = true
		item.LastRunAt = now
		item.RunCount++
		entry = *item
		fire = true
	}
	advanceSchedule(item, now)
	return entry, fire, true
}

func advanceSchedule(item *scheduleEntry, now time.Time) {
	switch item.Kind {
	case contract.ScheduleKindOnce:
		item.Enabled = false
		item.NextRunAt = time.Time{}
	case contract.ScheduleKindInterval:
		d, err := time.ParseDuration(item.Expr)
		if err != nil || d < minScheduleInterval {
			item.Enabled = false
			item.NextRunAt = time.Time{}
			return
		}
		next := item.NextRunAt.Add(d)
		for !next.After(now) {
			next = next.Add(d)
		}
		item.NextRunAt = next
	case contract.ScheduleKindCron:
		parsed, err := parseCron(item.Expr)
		if err != nil {
			item.Enabled = false
			item.NextRunAt = time.Time{}
			return
		}
		if next, ok := parsed.nextAfter(now); ok {
			item.NextRunAt = next
		} else {
			item.Enabled = false
			item.NextRunAt = time.Time{}
		}
	}
}

func earlierTime(earliest time.Time, item *scheduleEntry) time.Time {
	if !item.Enabled || item.NextRunAt.IsZero() {
		return earliest
	}
	if earliest.IsZero() || item.NextRunAt.Before(earliest) {
		return item.NextRunAt
	}
	return earliest
}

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
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, scheduleFilePerm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func newScheduleID() (string, error) {
	b := make([]byte, scheduleIDBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "sched-" + hex.EncodeToString(b), nil
}
