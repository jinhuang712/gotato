package harness

import (
	"sync"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/keylock"
)

// signInBook holds the last sign-in of each provider. It numbers the sign-ins
// of a provider, so that an older one that ends later changes nothing.
// [CONCURRENCY] mu is a leaf: no other lock is taken and nothing is called while it is held.
type signInBook struct {
	// opening lets one sign-in of a provider at a time take its number and open.
	// It is taken before mu, and never for an outcome.
	opening    keylock.Locks
	mu         sync.Mutex
	byProvider map[string]providerSignIns
}

// providerSignIns are the sign-ins of one provider.
type providerSignIns struct {
	// numbered is how many were started, and starting how many of them have
	// neither opened nor failed to.
	numbered, starting int
	// newest is the number of the newest one that opened or ended, and last
	// that one. One that failed to start is neither.
	newest int
	last   contract.SignIn
	// unsettled says that last failed while a newer one was starting, which may
	// have stopped it: it is shown as pending until none is starting.
	unsettled bool
}

// started says that a start is over, whether it opened or not.
func (p *providerSignIns) started() {
	p.starting--
	p.unsettled = p.unsettled && p.starting > 0
}

// shown is the last sign-in as the Clients see it.
func (p *providerSignIns) shown() contract.SignIn {
	if p.unsettled {
		return contract.SignIn{State: contract.SignInPending, URL: p.last.URL}
	}
	return p.last
}

func newSignInBook() signInBook { return signInBook{byProvider: map[string]providerSignIns{}} }

// change has edit change the sign-ins of the provider id.
func (b *signInBook) change(id string, edit func(p *providerSignIns)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.byProvider[id]
	edit(&p)
	b.byProvider[id] = p
}

// start numbers a new sign-in of the provider id, which opened or notOpened
// follows.
func (b *signInBook) start(id string) (seq int) {
	b.change(id, func(p *providerSignIns) {
		p.numbered++
		p.starting++
		seq = p.numbered
	})
	return seq
}

// notOpened says that a sign-in of the provider id could not start, which
// leaves the one before it as it is.
func (b *signInBook) notOpened(id string) { b.change(id, (*providerSignIns).started) }

// opened keeps the URL of the sign-in seq of the provider id, and returns the
// sign-in as it stands: pending, unless it ended already.
func (b *signInBook) opened(id string, seq int, url string) contract.SignIn {
	s := contract.SignIn{State: contract.SignInPending, URL: url}
	b.change(id, func(p *providerSignIns) {
		p.started()
		if seq < p.newest {
			return
		}
		// [CONCURRENCY] the sign-in may end before this line; its outcome is kept, and only its URL is added.
		if seq > p.newest {
			p.newest, p.last, p.unsettled = seq, s, false
		}
		p.last.URL = url
		s = p.shown()
	})
	return s
}

// end keeps the outcome of the sign-in seq of the provider id, and reports
// whether it counts: it is the newest one, and no newer one that is starting may
// have stopped it.
func (b *signInBook) end(id string, seq int, err error) (counts bool) {
	b.change(id, func(p *providerSignIns) {
		if seq < p.newest {
			return
		}
		if seq > p.newest {
			p.newest, p.last = seq, contract.SignIn{}
		}
		p.last.State, p.last.Message = contract.SignInConnected, ""
		if err != nil {
			p.last.State, p.last.Message = contract.SignInFailed, err.Error()
		}
		// [CONCURRENCY] a newer sign-in stops the older one before it opens itself, so a failure meanwhile is shown only when none opens.
		p.unsettled = err != nil && p.starting > 0 && seq < p.numbered
		counts = !p.unsettled
	})
	return counts
}

// state returns the last sign-in of the provider id, or false when none was
// started.
func (b *signInBook) state(id string) (contract.SignIn, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.byProvider[id]
	return p.shown(), p.newest > 0
}
