package profile

import (
	"context"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/runtime/store"
)

// Registry holds the definitions a host runs, by name, and answers one lookup
// for each. A name is registered once and a later registration replaces an
// earlier one, as a service that edits a definition expects, and a lookup sees
// what is registered when it is made. There are four registrations, two for each
// kind of definition:
//
//   - inline: the definition is a Go value (RegisterAgentProfileInline,
//     RegisterTaskSpecInline);
//   - from a store: the name is registered and its document is read from a
//     store.Definitions at every lookup (RegisterAgentProfileWithStore,
//     RegisterTaskSpecWithStore). The store is the service's own: its query, its
//     cache and its connection are not Gotato's, and a row that is not
//     registered by name is not a definition.
//
// There is no fallback store, no chain of them and no lookup that tries code
// and then a store: each name says where it comes from. A Registry is safe for
// concurrent use.
type Registry struct {
	catalog *Catalog
	agents  *definitions[AgentProfile]
	tasks   *definitions[TaskSpec]
}

// NewRegistry returns an empty Registry whose stored definitions resolve their
// names through catalog. A nil catalog holds nothing, so a stored AgentProfile
// that names a model fails to resolve.
func NewRegistry(catalog *Catalog) *Registry {
	return &Registry{
		catalog: catalog,
		agents: &definitions[AgentProfile]{label: "AgentProfile", kind: KindAgentProfile, decode: func(name string, doc []byte) (AgentProfile, error) {
			return decodeAgentProfile(name, doc, catalog)
		}},
		tasks: &definitions[TaskSpec]{label: "TaskSpec", kind: KindTaskSpec, decode: decodeTaskSpec},
	}
}

// RegisterAgentProfileInline registers p under its Name. It refuses a profile
// that cannot work: no Model, an unknown MaxEffect, a nil among its Tools and
// the like.
func (r *Registry) RegisterAgentProfileInline(p AgentProfile) error {
	p.Name = strings.TrimSpace(p.Name)
	if err := p.validate(); err != nil {
		return err
	}
	r.agents.put(p.Name, source[AgentProfile]{value: &p})
	return nil
}

// RegisterTaskSpecInline registers t under its Name. It refuses a TaskSpec that
// cannot work on its own; that it only narrows its AgentProfile is checked when
// it is looked up with the AgentProfile (Narrowed), since the profile may be
// registered later or replaced.
func (r *Registry) RegisterTaskSpecInline(t TaskSpec) error {
	t.Name = strings.TrimSpace(t.Name)
	if err := t.validate(); err != nil {
		return err
	}
	r.tasks.put(t.Name, source[TaskSpec]{value: &t})
	return nil
}

// RegisterAgentProfileWithStore registers name as an AgentProfile read from
// defs, under kind KindAgentProfile, at every lookup. The document is not read
// here: a row may be written after the name is registered.
func (r *Registry) RegisterAgentProfileWithStore(name string, defs store.Definitions) error {
	return r.agents.putStored(name, defs)
}

// RegisterTaskSpecWithStore registers name as a TaskSpec read from defs, under
// kind KindTaskSpec, at every lookup.
func (r *Registry) RegisterTaskSpecWithStore(name string, defs store.Definitions) error {
	return r.tasks.putStored(name, defs)
}

// AgentProfile returns the AgentProfile registered as name: the value, or the
// document read from its store, resolved through the Catalog. A name that is
// registered nowhere, and a stored one whose row is gone, fail with
// ErrNotRegistered; a name the Catalog lacks fails with ErrUnknownName.
func (r *Registry) AgentProfile(ctx context.Context, name string) (AgentProfile, error) {
	return r.agents.lookup(ctx, name)
}

// TaskSpec returns the TaskSpec registered as name, as AgentProfile does. It
// looks up no AgentProfile: Narrowed does.
func (r *Registry) TaskSpec(ctx context.Context, name string) (TaskSpec, error) {
	return r.tasks.lookup(ctx, name)
}

// Narrowed returns the AgentProfile t names, as t runs it: the check that t
// only narrows it, and that every name t keeps is known, is made here, once the
// profile is resolved whether it came inline or from a store, and then
// applying the TaskSpec. It is the one way a TaskSpec reaches a Session, for a
// registered TaskSpec and for one a request carries alike.
func (r *Registry) Narrowed(ctx context.Context, t TaskSpec) (AgentProfile, error) {
	if err := t.validate(); err != nil {
		return AgentProfile{}, err
	}
	p, err := r.AgentProfile(ctx, t.Profile)
	if err != nil {
		return AgentProfile{}, fmt.Errorf("TaskSpec %q: %w", t.Name, err)
	}
	if err := t.narrow(p, r.catalog); err != nil {
		return AgentProfile{}, err
	}
	return t.apply(p), nil
}

// AgentProfiles lists the registered AgentProfile names, sorted.
func (r *Registry) AgentProfiles() []string { return r.agents.names() }

// TaskSpecs lists the registered TaskSpec names, sorted.
func (r *Registry) TaskSpecs() []string { return r.tasks.names() }
