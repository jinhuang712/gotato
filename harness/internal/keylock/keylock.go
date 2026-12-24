// Package keylock gives one lock for each key, such as a Session or a path.
package keylock

import "sync"

// Locks are the locks of the keys in use. The zero Locks holds none, and none
// is kept once nobody uses it.
type Locks struct {
	mu    sync.Mutex
	locks map[string]*lock
}

type lock struct {
	mu sync.Mutex
	// users is how many hold the lock or wait for it.
	users int
}

// Lock waits until nobody holds the lock of key, and holds it until unlock is
// called.
func (l *Locks) Lock(key string) (unlock func()) {
	l.mu.Lock()
	if l.locks == nil {
		l.locks = map[string]*lock{}
	}
	entry := l.locks[key]
	if entry == nil {
		entry = &lock{}
		l.locks[key] = entry
	}
	entry.users++
	l.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		l.mu.Lock()
		defer l.mu.Unlock()
		entry.users--
		if entry.users == 0 {
			delete(l.locks, key)
		}
	}
}

// Users is how many hold the lock of key or wait for it, by which a test knows
// that a call waits its turn.
func (l *Locks) Users(key string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if entry := l.locks[key]; entry != nil {
		return entry.users
	}
	return 0
}
