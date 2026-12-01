package provider

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/llm/catalog"
)

// newestShown is how many models of a connected provider are offered when
// the person names none.
const newestShown = 4

// idSeparator parts a provider from a model in a model ID.
const idSeparator = "/"

// preferredEffort is the effort a model is given when nothing names one and
// it takes it.
const preferredEffort = "high"

// Account is a provider as the person has it: the catalog's facts with the
// person's put over them, and its key.
type Account struct {
	ID string
	catalog.Provider
	// Added is true when the person names the provider in the models file.
	Added bool
	// key is the provider's key; empty is not connected. It is never
	// written out.
	key string
}

// Connected reports whether the provider's key is set.
func (a Account) Connected() bool { return a.key != "" }

// KeyVariable is the variable to set the provider's key in.
func (a Account) KeyVariable() string {
	if len(a.Env) == 0 {
		return ""
	}
	return a.Env[0]
}

// Setup is every provider and the person's choices, as their files stand
// when it is read.
type Setup struct {
	// Accounts are every provider, by ID.
	Accounts []Account
	// Default is the model and effort a new conversation uses: the person's,
	// else the cheapest model offered. Its Model is empty when no provider is
	// connected.
	Default  Choice
	show     []string
	problems []string
}

// Read reads the person's files in dir, the key file and the models file,
// over the catalog of src, whose models it asks for only of the providers
// connected or added. getenv reads the environment; nil is os.Getenv. A file
// that cannot be read is a problem, and the rest still works.
func Read(src catalog.Source, dir string, getenv func(string) string) Setup {
	if getenv == nil {
		getenv = os.Getenv
	}
	var s Setup
	keys, err := readKeys(dir)
	if err != nil {
		s.problems = append(s.problems, err.Error())
	}
	settings, err := readSettings(dir)
	if err != nil {
		s.problems = append(s.problems, err.Error())
	}
	providers, err := providersOf(src, settings, keys, getenv)
	if err != nil {
		s.problems = append(s.problems, err.Error())
	}
	for _, id := range slices.Sorted(maps.Keys(providers)) {
		p := providers[id]
		if !p.Wire.Known() || p.Endpoint == "" {
			s.problems = append(s.problems, fmt.Sprintf("%s: the provider %s names no known wire and endpoint", contract.ModelsFile, id))
			continue
		}
		_, added := settings.Providers[id]
		s.Accounts = append(s.Accounts, Account{ID: id, Provider: p, Added: added, key: keyOf(p.Env, getenv, keys)})
	}
	s.show = settings.Show
	s.Default = s.defaultOf(settings.Default)
	return s
}

// providersOf is every provider of src with the person's facts of the
// models file put over it. It asks src for the models of only the providers
// connected or added.
func providersOf(src catalog.Source, settings Settings, keys map[string]string, getenv func(string) string) (map[string]catalog.Provider, error) {
	c, err := src.Lean(func(id string, p catalog.Provider) bool {
		_, added := settings.Providers[id]
		return added || keyOf(p.Env, getenv, keys) != ""
	})
	providers := maps.Clone(c.Providers)
	if providers == nil {
		providers = map[string]catalog.Provider{}
	}
	for id, p := range settings.Providers {
		if p.Key != "" {
			p.Env = append([]string{p.Key}, p.Env...)
		}
		providers[id] = providers[id].Over(p.Provider)
	}
	return providers, err
}

// keyOf is the first key of names set in the environment or in the file.
func keyOf(names []string, getenv func(string) string, file map[string]string) string {
	for _, name := range names {
		if value := cmp.Or(getenv(name), file[name]); value != "" {
			return value
		}
	}
	return ""
}

// defaultOf is the default of the person's choice, else the cheapest model
// offered, with an effort the model takes.
func (s *Setup) defaultOf(chosen Choice) Choice {
	id := ""
	if chosen.Model != "" {
		if found, ok := s.Find(chosen.Model); ok && found.Account.Connected() {
			id = found.ID
		} else {
			s.problems = append(s.problems, fmt.Sprintf("%s: the default model %s is not offered", contract.ModelsFile, chosen.Model))
		}
	}
	if id == "" {
		id = cheapest(s.Offered())
	}
	if id == "" {
		return Choice{}
	}
	found, _ := s.Find(id)
	return Choice{Model: id, Effort: found.EffortOr(chosen.Effort)}
}

// Problems are what could not be read of the person's files.
func (s Setup) Problems() []string { return s.problems }

// Connected reports whether any provider is connected.
func (s Setup) Connected() bool {
	return slices.ContainsFunc(s.Accounts, Account.Connected)
}

// Found is a model of a provider.
type Found struct {
	// ID is the model's whole ID, "<provider>/<model>", and Name its ID
	// at its provider.
	ID, Name string
	Account  Account
	catalog.Model
}

// Find finds a model by its whole ID. An ID with no known provider is the
// model of the first connected provider that has it, as a Session made
// before IDs named providers stored it.
func (s Setup) Find(id string) (Found, bool) {
	if provider, name, ok := strings.Cut(id, idSeparator); ok {
		for _, a := range s.Accounts {
			if m, has := a.Models[name]; has && a.ID == provider {
				return Found{ID: id, Name: name, Account: a, Model: m}, true
			}
		}
	}
	for _, a := range s.Accounts {
		if m, has := a.Models[id]; has && a.Connected() {
			return Found{ID: a.ID + idSeparator + id, Name: id, Account: a, Model: m}, true
		}
	}
	return Found{}, false
}

// Takes reports whether the model takes effort; an empty effort is taken by
// a model that takes none.
func (f Found) Takes(effort string) bool {
	if len(f.Efforts) == 0 {
		return effort == ""
	}
	return slices.Contains(f.Efforts, effort)
}

// EffortOr is effort when the model takes it, else the effort the model is
// given by default: high when it takes it, else its least, else none.
func (f Found) EffortOr(effort string) string {
	switch {
	case len(f.Efforts) == 0:
		return ""
	case f.Takes(effort):
		return effort
	case f.Takes(preferredEffort):
		return preferredEffort
	default:
		return f.Efforts[0]
	}
}

// Offered are the models the selector offers: the ones the person shows,
// else the newest of each connected provider, newest first.
func (s Setup) Offered() []contract.ModelInfo {
	if len(s.show) > 0 {
		return s.shown()
	}
	var out []contract.ModelInfo
	for _, a := range s.Accounts {
		if a.Connected() {
			out = append(out, a.newest()...)
		}
	}
	return out
}

// shown are the models the person shows whose provider is connected.
func (s Setup) shown() []contract.ModelInfo {
	var out []contract.ModelInfo
	for _, id := range s.show {
		if found, ok := s.Find(id); ok && found.Account.Connected() {
			out = append(out, found.Info())
		}
	}
	return out
}

// newest are the provider's newest models, newest first.
func (a Account) newest() []contract.ModelInfo {
	all := a.All()
	return all[:min(newestShown, len(all))]
}

// All are every model of the provider, newest first.
func (a Account) All() []contract.ModelInfo {
	names := slices.SortedFunc(maps.Keys(a.Models), func(x, y string) int {
		return cmp.Or(cmp.Compare(a.Models[y].Released, a.Models[x].Released), cmp.Compare(x, y))
	})
	out := make([]contract.ModelInfo, 0, len(names))
	for _, name := range names {
		out = append(out, Found{ID: a.ID + idSeparator + name, Name: name, Account: a, Model: a.Models[name]}.Info())
	}
	return out
}

// Info is the model as the catalog route lists it.
func (f Found) Info() contract.ModelInfo {
	return contract.ModelInfo{
		ID: f.ID, Name: cmp.Or(f.Model.Name, f.Name), Provider: cmp.Or(f.Account.Name, f.Account.ID),
		WindowTokens: f.Window, Efforts: f.Efforts, Rates: ratesOf(f.Rates),
	}
}

// ratesOf is the catalog's rates as the catalog route lists them.
func ratesOf(r *catalog.Rates) *contract.Rates {
	if r == nil {
		return nil
	}
	out := &contract.Rates{Input: r.Input, CacheRead: r.CacheRead, CacheWrite: r.CacheWrite, Output: r.Output}
	for _, t := range r.Tiers {
		out.Tiers = append(out.Tiers, contract.RateTier(t))
	}
	return out
}

// Providers are every provider as the catalog route lists them.
func (s Setup) Providers() []contract.ProviderInfo {
	out := make([]contract.ProviderInfo, len(s.Accounts))
	for i, a := range s.Accounts {
		out[i] = a.Info()
	}
	return out
}

// Info is the provider as the catalog route lists it.
func (a Account) Info() contract.ProviderInfo {
	return contract.ProviderInfo{ID: a.ID, Name: cmp.Or(a.Name, a.ID), Connected: a.Connected(), KeyVariable: a.KeyVariable(), Added: a.Added}
}

// Account is the provider of an ID.
func (s Setup) Account(id string) (Account, bool) {
	for _, a := range s.Accounts {
		if a.ID == id {
			return a, true
		}
	}
	return Account{}, false
}

// Shows reports whether the composer offers the model of a whole ID.
func (s Setup) Shows(id string) bool {
	return slices.ContainsFunc(s.Offered(), func(m contract.ModelInfo) bool { return m.ID == id })
}

// cheapest is the ID of the offered model with the lowest input rate, so
// that a person who only wrote a key never pays for the dearest model
// without choosing it. With no rates known it is the first model offered,
// and "" when none is.
func cheapest(offered []contract.ModelInfo) string {
	id, low := "", 0.0
	for _, m := range offered {
		if m.Rates == nil {
			continue
		}
		if id == "" || m.Rates.Input < low {
			id, low = m.ID, m.Rates.Input
		}
	}
	if id == "" && len(offered) > 0 {
		return offered[0].ID
	}
	return id
}
