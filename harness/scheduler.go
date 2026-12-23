package harness

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"maps"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const (
	minScheduleInterval = time.Second
	maxAfterDelay       = 30 * 24 * time.Hour
	scheduleIDBytes     = 4
	// maxScheduleWait is how long the scheduler rests at most. A timer stands
	// still while the computer sleeps, so the clock is read again this often.
	maxScheduleWait = time.Minute
)

var errNoSchedule = models.ErrorOf(models.CodeNotFound, "harness: no such schedule")

type scheduleEntry struct {
	contract.ScheduleInfo

	CollabGroup string `json:"collab_group,omitempty"`
	SpawnDepth  int    `json:"spawn_depth,omitempty"`
	// MCPOff names the MCP servers that were off for the parent Session when it
	// made the schedule, or when it was deleted. A firing reads them once the
	// parent is gone.
	MCPOff []string `json:"mcp_off,omitempty"`
}

// scheduler runs the schedules of a book as they come due. Each Daemon on a
// data directory has one, and a tick goes to the one that claims it in the book.
type scheduler struct {
	h    *Harness
	book scheduleBook
	wake chan struct{}
	// leftToYounger says that a Daemon that started after this one runs the
	// schedules, by the last look at the others.
	leftToYounger atomic.Bool

	mu sync.Mutex
	// running are the schedules whose Run goes on here.
	running map[string]bool
}

func newScheduler(h *Harness) *scheduler {
	s := &scheduler{h: h, wake: make(chan struct{}, 1), running: map[string]bool{}}
	if h.cfg.DataDir != "" {
		s.book.path = filepath.Join(h.cfg.DataDir, schedulesFile)
	}
	return s
}

// settleMissed settles the schedules that came due while no Daemon ran.
func (s *scheduler) settleMissed() {
	if err := s.book.recover(s.h.now()); err != nil {
		log.Printf("harness: the missed schedules are not settled: %v", err)
	}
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

// changed wakes the scheduler and tells the Clients.
func (s *scheduler) changed() {
	s.poke()
	s.h.hub.send(contract.NoticeSchedules)
}

// activeCount is how many schedules keep the Daemon alive: those whose Run goes
// on here, and those that wait, unless a younger Daemon runs them.
func (s *scheduler) activeCount() int {
	s.mu.Lock()
	active := maps.Clone(s.running)
	s.mu.Unlock()
	if s.leftToYounger.Load() {
		return len(active)
	}
	// [LIVENESS] a file that cannot be read runs no schedule, so it keeps no Daemon alive. claimDue logs why.
	items, _ := s.book.read()
	for id, item := range items {
		if item.Enabled {
			active[id] = true
		}
	}
	return len(active)
}

func (s *scheduler) list() ([]contract.ScheduleInfo, error) {
	items, err := s.book.read()
	if err != nil {
		return nil, err
	}
	out := make([]contract.ScheduleInfo, 0, len(items))
	for _, item := range items {
		out = append(out, item.ScheduleInfo)
	}
	slices.SortFunc(out, func(a, b contract.ScheduleInfo) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}

func (s *scheduler) add(entry *scheduleEntry) (contract.ScheduleInfo, error) {
	id, err := newScheduleID()
	if err != nil {
		return contract.ScheduleInfo{}, err
	}
	entry.ID = id
	entry.CreatedAt = s.h.now()
	entry.Enabled = true
	if err := s.book.change(func(items schedules) bool {
		items[id] = entry
		return true
	}); err != nil {
		return contract.ScheduleInfo{}, err
	}
	s.changed()
	return entry.ScheduleInfo, nil
}

func (s *scheduler) cancel(id string) error {
	found := false
	if err := s.book.change(func(items schedules) bool {
		_, found = items[id]
		delete(items, id)
		return found
	}); err != nil {
		return err
	}
	if !found {
		return errNoSchedule
	}
	s.changed()
	return nil
}

func (s *scheduler) cancelForParent(parentID string) {
	canceled := false
	err := s.book.change(func(items schedules) bool {
		before := len(items)
		maps.DeleteFunc(items, func(_ string, item *scheduleEntry) bool {
			return item.ParentSession == parentID && item.Mode == contract.SpawnModeNotify
		})
		canceled = len(items) != before
		return canceled
	})
	if err == nil && canceled {
		s.changed()
	}
}

// keepMCPOff gives the schedules that outlive the Session parentID the MCP
// servers that are off for it. No Client sees them, so it sends no notice.
func (s *scheduler) keepMCPOff(parentID string, off []string) {
	_ = s.book.change(func(items schedules) (changed bool) {
		for _, item := range items {
			if item.ParentSession != parentID || item.Mode == contract.SpawnModeNotify || slices.Equal(item.MCPOff, off) {
				continue
			}
			item.MCPOff = off
			changed = true
		}
		return changed
	})
}

// keptMCPOff is what the schedule that entry is a copy of has as off now, or
// what entry has when that schedule is gone.
func (s *scheduler) keptMCPOff(entry scheduleEntry) ([]string, error) {
	items, err := s.book.read()
	if err != nil {
		return nil, err
	}
	if item := items[entry.ID]; item != nil {
		return item.MCPOff, nil
	}
	return slices.Clone(entry.MCPOff), nil
}

func (s *scheduler) loop() {
	for {
		for _, entry := range s.claimDue() {
			s.h.orch.wg.Go(func() {
				defer s.end(entry.ID)
				s.h.runScheduled(entry)
			})
		}
		if !s.rest() {
			return
		}
	}
}

// rest waits until the next schedule comes due, or until something changed, and
// reports whether the scheduler goes on.
func (s *scheduler) rest() bool {
	// A file that cannot be read now is looked at again after maxScheduleWait.
	items, _ := s.book.read()
	timer := time.NewTimer(restBefore(items, s.h.now()))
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

// restBefore is how long the scheduler may rest before the next of the schedules
// comes due. One that is due already waits for a slot, or for another Daemon.
func restBefore(items schedules, now time.Time) time.Duration {
	wait := maxScheduleWait
	for _, item := range items {
		if item.Enabled && item.NextRunAt.After(now) {
			wait = min(wait, item.NextRunAt.Sub(now))
		}
	}
	return wait
}

// claimDue takes the schedules that are due for this Daemon, each with a slot
// for its Run. The caller runs each and ends it.
func (s *scheduler) claimDue() []scheduleEntry {
	// [LIVENESS] the younger of two Daemons runs the schedules, so the older one ends once its own work is done.
	if s.h.isDraining() || s.leftToYounger.Load() {
		return nil
	}
	now := s.h.now()
	// The file is locked and written only when there is something to claim.
	items, err := s.book.read()
	if err != nil {
		log.Printf("harness: no schedule runs: %v", err)
		return nil
	}
	if len(items.due(now)) == 0 {
		return nil
	}
	var claimed []scheduleEntry
	err = s.book.change(func(items schedules) (changed bool) {
		claimed, changed = s.claim(items.due(now), now)
		return changed
	})
	if err != nil {
		// [DATA-LOSS] a claim that was not saved would run again at the next look, or in another Daemon.
		for _, entry := range claimed {
			s.end(entry.ID)
		}
		return nil
	}
	return claimed
}

// claim moves each of the schedules in due on to its next tick, but for those
// that wait for a slot, and returns the ones to run.
func (s *scheduler) claim(due []*scheduleEntry, now time.Time) (claimed []scheduleEntry, changed bool) {
	for _, item := range due {
		fires, waits := s.begin(item.ID)
		if waits {
			continue
		}
		if fires {
			item.LastRunAt = now
			item.RunCount++
			claimed = append(claimed, *item)
		}
		advanceSchedule(item, now)
		changed = true
	}
	return claimed, changed
}

// begin takes a slot for a Run of the schedule. It fires unless its last Run
// still goes, and waits while no slot is free.
func (s *scheduler) begin(id string) (fires, waits bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running[id] {
		return false, false
	}
	if !s.h.orch.acquireSpawnSlot() {
		return false, true
	}
	s.running[id] = true
	return true, false
}

// end gives back what begin took.
func (s *scheduler) end(id string) {
	s.mu.Lock()
	delete(s.running, id)
	s.mu.Unlock()
	s.h.orch.releaseSpawnSlot()
	s.h.hub.send(contract.NoticeSchedules)
}

// giveBack makes a tick due again that this Daemon claimed and did not run.
func (s *scheduler) giveBack(entry scheduleEntry) {
	_ = s.book.change(func(items schedules) bool {
		item := items[entry.ID]
		if item == nil {
			return false
		}
		item.Enabled, item.NextRunAt = true, entry.NextRunAt
		item.RunCount--
		return true
	})
}

func (s *scheduler) recordOutcome(id, sessionID, status string) {
	_ = s.book.change(func(items schedules) bool {
		item := items[id]
		if item == nil {
			return false
		}
		item.LastSessionID = sessionID
		item.LastStatus = status
		return true
	})
	s.h.hub.send(contract.NoticeSchedules)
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

func newScheduleID() (string, error) {
	b := make([]byte, scheduleIDBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "sched-" + hex.EncodeToString(b), nil
}
