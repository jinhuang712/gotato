package harness

import "sync"

// keyedLocker provides per-key mutual exclusion without holding a global lock
// across I/O or retaining idle mutexes in memory.
type keyedLocker struct {
	mu    sync.Mutex
	locks map[string]*keyedLock
}

type keyedLock struct {
	mu   sync.Mutex
	refs int
}

// lock acquires the mutex for key and returns its unlock function.
func (l *keyedLocker) lock(key string) func() {
	l.mu.Lock()
	if l.locks == nil {
		l.locks = map[string]*keyedLock{}
	}
	entry := l.locks[key]
	if entry == nil {
		entry = &keyedLock{}
		l.locks[key] = entry
	}
	entry.refs++
	l.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		l.mu.Lock()
		entry.refs--
		if entry.refs == 0 && l.locks[key] == entry {
			delete(l.locks, key)
		}
		l.mu.Unlock()
	}
}

// coalescer runs an asynchronous background task at most one invocation at a
// time, re-running once more whenever additional triggers arrive while busy.
type coalescer struct {
	mu      sync.Mutex
	running bool
	dirty   bool
}

// trigger schedules fn on wg, coalescing overlapping requests.
func (c *coalescer) trigger(wg *sync.WaitGroup, fn func()) {
	c.mu.Lock()
	if c.running {
		c.dirty = true
		c.mu.Unlock()
		return
	}
	c.running = true
	c.mu.Unlock()

	wg.Go(func() {
		for {
			fn()
			c.mu.Lock()
			if !c.dirty {
				c.running = false
				c.mu.Unlock()
				return
			}
			c.dirty = false
			c.mu.Unlock()
		}
	})
}
