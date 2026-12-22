package harness

import (
	"sync"

	"github.com/jinhuang712/gotato/harness/contract"
)

// signInBook holds the last sign-in of each provider. It numbers the sign-ins
// of a provider, so that an older one that ends later changes nothing.
// [CONCURRENCY] mu is a leaf: no other lock is taken and nothing is called while it is held.
type signInBook struct {
	mu sync.Mutex
	// last is the newest sign-in of each provider, as the Clients see it.
	last map[string]contract.SignIn
	// started is the number of the newest sign-in of each provider, and ended
	// that of the last one that ended.
	started map[string]int
	ended   map[string]int
}

func newSignInBook() signInBook {
	return signInBook{
		last:    map[string]contract.SignIn{},
		started: map[string]int{},
		ended:   map[string]int{},
	}
}

// start numbers a new sign-in of the provider id. It is the newest from now on.
func (b *signInBook) start(id string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.started[id]++
	return b.started[id]
}

// opened keeps the URL of the sign-in seq of the provider id, and returns the
// sign-in as it stands: pending, unless it ended already.
func (b *signInBook) opened(id string, seq int, url string) contract.SignIn {
	b.mu.Lock()
	defer b.mu.Unlock()
	// [CONCURRENCY] the sign-in may end before this line; its outcome is kept, and only its URL is added.
	s := b.last[id]
	if b.ended[id] != seq {
		s = contract.SignIn{State: contract.SignInPending}
	}
	s.URL = url
	if b.started[id] == seq {
		b.last[id] = s
	}
	return s
}

// end keeps the outcome of the sign-in seq of the provider id, and reports
// whether it is the newest one, whose outcome counts.
func (b *signInBook) end(id string, seq int, err error) bool {
	state, message := contract.SignInConnected, ""
	if err != nil {
		state, message = contract.SignInFailed, err.Error()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// [CONCURRENCY] an older sign-in, stopped by a newer one, does not overwrite the newer one's state.
	if seq != b.started[id] {
		return false
	}
	b.ended[id] = seq
	s := b.last[id]
	s.State, s.Message = state, message
	b.last[id] = s
	return true
}

// state returns the last sign-in of the provider id, or false when none was
// started.
func (b *signInBook) state(id string) (contract.SignIn, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s, ok := b.last[id]
	return s, ok
}
