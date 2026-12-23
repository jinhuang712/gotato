package harness

import (
	"sync"

	"github.com/jinhuang712/gotato/models"
)

// registeredProfile is a profile as it was last registered: its model, the
// lower-effort model it uses for segment merges when one exists, the facts the
// model stated then, which chose its tools and Extensions, and the soft ceiling
// the person stated for it.
type registeredProfile struct {
	model       models.Model
	mergeModel  models.Model
	mergeEffort string
	facts       models.ModelFacts
	softCeiling int
}

// upToDate reports whether p was registered with what next states, so that
// next needs no registration. The models themselves are not compared.
func (p registeredProfile) upToDate(next registeredProfile) bool {
	return p.facts == next.facts && p.softCeiling == next.softCeiling && p.mergeEffort == next.mergeEffort
}

// profileBook holds each profile as it was last registered, by name.
// [CONCURRENCY] mu is held while a profile is installed, so the book and the Runner's registry never disagree. Only the registry's own lock is taken under it: never sessionBook.mu, and never a callback of Config.
type profileBook struct {
	mu     sync.Mutex
	byName map[string]registeredProfile
}

func newProfileBook() profileBook {
	return profileBook{byName: map[string]registeredProfile{}}
}

// lookup returns the profile name as it was last registered.
func (b *profileBook) lookup(name string) (registeredProfile, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	reg, ok := b.byName[name]
	return reg, ok
}

// register installs next as the profile name, unless another caller registered
// the same since next was put together. A profile registered again keeps the
// models it has. install runs with mu held, so it may do no more than put the
// profile it is given in the registry; when it fails, the book is unchanged.
func (b *profileBook) register(name string, next registeredProfile, install func(registeredProfile) error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if now, ok := b.byName[name]; ok {
		if now.upToDate(next) {
			return nil
		}
		next.model = now.model
		if now.mergeEffort == next.mergeEffort {
			next.mergeModel = now.mergeModel
		}
	}
	if err := install(next); err != nil {
		return err
	}
	b.byName[name] = next
	return nil
}
