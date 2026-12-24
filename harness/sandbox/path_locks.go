package sandbox

import "sync"

// pathLocks holds the paths that are in use, each by one caller at a time. The
// zero pathLocks holds none.
type pathLocks struct {
	mu   sync.Mutex
	held map[string]bool
	// freed wakes those who wait for a path.
	freed *sync.Cond
}

// lock waits until nobody holds path, and holds it until unlock is called.
func (p *pathLocks) lock(path string) (unlock func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.held == nil {
		p.held, p.freed = map[string]bool{}, sync.NewCond(&p.mu)
	}
	for p.held[path] {
		p.freed.Wait()
	}
	p.held[path] = true
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.held, path)
		p.freed.Broadcast()
	}
}
