package harness

import "sync"

// maxConcurrentSpawns bounds the Sessions of this Harness that run for a spawn or
// a schedule at once.
const maxConcurrentSpawns = 16

// spawnSlots counts them.
// [CONCURRENCY] mu is a leaf: no other lock is taken while it is held.
type spawnSlots struct {
	mu    sync.Mutex
	taken int
}

// take takes a slot, or reports false when none is free.
func (s *spawnSlots) take() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.taken >= maxConcurrentSpawns {
		return false
	}
	s.taken++
	return true
}

func (s *spawnSlots) giveBack() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.taken--
}

func (s *spawnSlots) inUse() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.taken
}

// releaseSlot gives a slot back, for which a schedule may wait.
func (h *Harness) releaseSlot() {
	h.slots.giveBack()
	h.sched.poke()
}
