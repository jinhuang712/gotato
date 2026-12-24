package harness

import "sync"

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
