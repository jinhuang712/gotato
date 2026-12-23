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
	"github.com/jinhuang712/gotato/harness/internal/schedule"
	"github.com/jinhuang712/gotato/models"
)

// maxScheduleWait is how long the scheduler rests at most. A timer stands still
// while the computer sleeps, so the clock is read again this often.
const maxScheduleWait = time.Minute

var errNoSchedule = models.ErrorOf(models.CodeNotFound, "harness: no such schedule")

// scheduler runs the schedules of a book as they come due. Each Daemon on a
// data directory has one, and a tick goes to the one that claims it in the book.
type scheduler struct {
	h    *Harness
	book schedule.Book
	wake chan struct{}
	// leftToYounger says that a Daemon that started after this one runs the
	// schedules, by the last look at the others.
	leftToYounger atomic.Bool

	mu sync.Mutex
	// running are the schedules whose Run goes on here.
	running map[string]bool
	// clock gives the time in a test, and is nil otherwise.
	clock func() time.Time
}

func newScheduler(h *Harness) *scheduler {
	s := &scheduler{h: h, wake: make(chan struct{}, 1), running: map[string]bool{}}
	if h.cfg.DataDir != "" {
		s.book.Path = filepath.Join(h.cfg.DataDir, schedule.File)
	}
	return s
}

// settleMissed settles the schedules that came due while no Daemon ran.
func (s *scheduler) settleMissed() {
	now := s.now()
	// One that came due just now is not missed: this Daemon runs it, or one that still goes is about to.
	if err := s.book.SettleMissed(now.Add(-maxScheduleWait), now); err != nil {
		log.Printf("harness: the missed schedules are not settled: %v", err)
	}
}

// now is the time of the wall clock. What a time.Time holds beside it stands
// still while the computer sleeps, and would make a schedule late by as long.
func (s *scheduler) now() time.Time {
	s.mu.Lock()
	clock := s.clock
	s.mu.Unlock()
	if clock != nil {
		return clock()
	}
	return time.Now().Round(0)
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
	items, _ := s.book.Read()
	for id, item := range items {
		if item.Enabled {
			active[id] = true
		}
	}
	return len(active)
}

func (s *scheduler) list() ([]contract.ScheduleInfo, error) {
	items, err := s.book.Read()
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

func (s *scheduler) add(entry *schedule.Entry) (contract.ScheduleInfo, error) {
	entry.ID, entry.CreatedAt, entry.Enabled = newScheduleID(), s.now(), true
	err := s.book.Change(func(items schedule.Items) bool {
		items[entry.ID] = entry
		return true
	})
	if err != nil {
		return contract.ScheduleInfo{}, err
	}
	s.changed()
	return entry.ScheduleInfo, nil
}

func (s *scheduler) cancel(id string) error {
	found := false
	err := s.book.Change(func(items schedule.Items) bool {
		_, found = items[id]
		delete(items, id)
		return found
	})
	if err != nil {
		return err
	}
	if !found {
		return errNoSchedule
	}
	s.changed()
	return nil
}

// edit is Change of the book for a caller that goes on when it fails, which is
// logged with what is left undone. It reports whether something was changed.
func (s *scheduler) edit(undone string, change func(items schedule.Items) (changed bool)) bool {
	changed := false
	err := s.book.Change(func(items schedule.Items) bool {
		changed = change(items)
		return changed
	})
	if err != nil {
		log.Printf("harness: %s: %v", undone, err)
	}
	return changed && err == nil
}

// cancelForParent cancels the schedules that report to the Session parentID.
func (s *scheduler) cancelForParent(parentID string) {
	canceled := s.edit("the schedules of "+parentID+" are not canceled", func(items schedule.Items) bool {
		before := len(items)
		maps.DeleteFunc(items, func(_ string, item *schedule.Entry) bool {
			return item.ParentSession == parentID && item.Mode == contract.SpawnModeNotify
		})
		return len(items) != before
	})
	if canceled {
		s.changed()
	}
}

// keepMCPOff gives the schedules that outlive the Session parentID the MCP
// servers that are off for it. No Client sees them, so it sends no notice.
func (s *scheduler) keepMCPOff(parentID string, off []string) {
	s.edit("the schedules of "+parentID+" do not know its MCP servers", func(items schedule.Items) (changed bool) {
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
func (s *scheduler) keptMCPOff(entry schedule.Entry) ([]string, error) {
	items, err := s.book.Read()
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
	items, _ := s.book.Read()
	timer := time.NewTimer(restBefore(items, s.now()))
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
func restBefore(items schedule.Items, now time.Time) time.Duration {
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
func (s *scheduler) claimDue() []schedule.Entry {
	// [LIVENESS] the younger of two Daemons runs the schedules, so the older one ends once its own work is done.
	if s.h.isDraining() || s.leftToYounger.Load() {
		return nil
	}
	now := s.now()
	// The file is locked and written only when there is something to claim.
	items, err := s.book.Read()
	if err != nil {
		log.Printf("harness: no schedule runs: %v", err)
		return nil
	}
	if len(items.Due(now)) == 0 {
		return nil
	}
	var claimed []schedule.Entry
	err = s.book.Change(func(items schedule.Items) (changed bool) {
		claimed, changed = s.claim(items.Due(now), now)
		return changed
	})
	if err != nil {
		log.Printf("harness: the schedules that are due do not run: %v", err)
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
func (s *scheduler) claim(due []*schedule.Entry, now time.Time) (claimed []schedule.Entry, changed bool) {
	for _, item := range due {
		switch s.begin(item.ID) {
		case tickWaits:
			continue
		case tickFires:
			item.LastRunAt = now
			item.RunCount++
			claimed = append(claimed, *item)
		case tickSkipped:
		}
		item.Advance(now)
		changed = true
	}
	return claimed, changed
}

// tick is what becomes of a schedule that is due.
type tick int

const (
	// tickFires has its Run start now.
	tickFires tick = iota
	// tickSkipped passes, since the last Run of the schedule still goes.
	tickSkipped
	// tickWaits stays due, since no slot is free.
	tickWaits
)

// begin takes a slot for a Run of the schedule when it fires.
func (s *scheduler) begin(id string) tick {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running[id] {
		return tickSkipped
	}
	if !s.h.orch.acquireSpawnSlot() {
		return tickWaits
	}
	s.running[id] = true
	return tickFires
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
func (s *scheduler) giveBack(entry schedule.Entry) {
	s.edit("the schedule "+entry.ID+" missed a run", func(items schedule.Items) bool {
		item := items[entry.ID]
		if item == nil {
			return false
		}
		item.Enabled, item.NextRunAt = true, entry.NextRunAt
		item.RunCount--
		return true
	})
}

// recordOutcome notes how the last Run of the schedule ended, and in which
// Session.
func (s *scheduler) recordOutcome(id, sessionID, status string) {
	s.edit("the last run of "+id+" is not noted", func(items schedule.Items) bool {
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

// newScheduleID is short, since a person and a model read it.
func newScheduleID() string {
	var id [4]byte
	_, _ = rand.Read(id[:]) // It never fails.
	return "sched-" + hex.EncodeToString(id[:])
}
