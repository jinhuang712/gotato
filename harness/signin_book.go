package harness

import (
	"sync"

	"github.com/jinhuang712/gotato/harness/contract"
)

// signInBook holds the last sign-in of each provider. It numbers the sign-ins
// of a provider, so that an older one that ends later changes nothing.
// [CONCURRENCY] mu is a leaf: no other lock is taken and nothing is called while it is held.
type signInBook struct {
	mu         sync.Mutex
	byProvider map[string]providerSignIns
}

// providerSignIns are the sign-ins of one provider.
type providerSignIns struct {
	// numbered is how many were started, and starting how many of them have
	// neither opened nor failed to.
	numbered, starting int
	// newest is the number of the newest one that opened or ended, and shown
	// that one as the Clients see it. One that failed to start is neither.
	newest int
	shown  contract.SignIn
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
func (b *signInBook) notOpened(id string) {
	b.change(id, func(p *providerSignIns) { p.starting-- })
}

// opened keeps the URL of the sign-in seq of the provider id, and returns the
// sign-in as it stands: pending, unless it ended already.
func (b *signInBook) opened(id string, seq int, url string) contract.SignIn {
	s := contract.SignIn{State: contract.SignInPending}
	b.change(id, func(p *providerSignIns) {
		p.starting--
		// [CONCURRENCY] the sign-in may end before this line; its outcome is kept, and only its URL is added.
		if p.newest == seq {
			s = p.shown
		}
		s.URL = url
		if p.newest <= seq {
			p.newest, p.shown = seq, s
		}
	})
	return s
}

// end keeps the outcome of the sign-in seq of the provider id, and reports
// whether it is the newest one, whose outcome counts.
func (b *signInBook) end(id string, seq int, err error) (counts bool) {
	b.change(id, func(p *providerSignIns) {
		// [CONCURRENCY] a newer sign-in stops the older one before it opens itself, so that end is no outcome to show.
		stopped := err != nil && p.starting > 0 && seq < p.numbered
		if counts = seq >= p.newest && !stopped; !counts {
			return
		}
		if seq > p.newest {
			p.newest, p.shown = seq, contract.SignIn{}
		}
		p.shown.State, p.shown.Message = contract.SignInConnected, ""
		if err != nil {
			p.shown.State, p.shown.Message = contract.SignInFailed, err.Error()
		}
	})
	return counts
}

// state returns the last sign-in of the provider id, or false when none was
// started.
func (b *signInBook) state(id string) (contract.SignIn, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.byProvider[id]
	return p.shown, p.newest > 0
}
