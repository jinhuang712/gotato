// Package accounts holds the person's account on this machine: the key
// file, which connects a provider, and the models file, which states the
// default, the models offered, and providers the catalog lacks. It reads and
// writes both, puts them over the catalog of providers, and lists the
// providers and models as the window reads them.
package accounts

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/provider"
)

// newestShown is how many models of a connected provider are offered when
// the person names none.
const newestShown = 4

// Account is a provider as the person has it: the catalog's facts with the
// person's put over them, and its key.
type Account struct {
	provider.Account

	// Added is true when the person names the provider in the models file.
	Added bool
}

// Setup is every provider and the person's choices, as their files stand
// when it is read.
type Setup struct {
	// Accounts are every provider, by ID.
	Accounts []Account
	// reach are the providers of Accounts, as a model is found and built on
	// them.
	reach []provider.Account
	// Default is the model and effort a new conversation uses: the person's,
	// else the cheapest model offered. Its Model is empty when no provider is
	// connected.
	Default      Choice
	show         []string
	softCeilings map[string]int
	scenarios    map[string]contract.Scenario
	problems     []string
}

// Read reads the person's files in dir, the key file and the models file,
// over the catalog of src, whose models it asks for only of the providers
// connected or added. getenv reads the environment; nil is os.Getenv. A file
// that cannot be read is a problem, and the rest still works.
func Read(src catalog.Source, dir string, getenv func(string) string) Setup {
	return readSetup(src, dir, getenv, defaultAPI)
}

// readSetup is Read with the ChatGPT provider on the plan's API at api.
func readSetup(src catalog.Source, dir string, getenv func(string) string, api string) Setup {
	if getenv == nil {
		getenv = os.Getenv
	}
	var s Setup
	keys, settings, record := s.readFiles(dir)
	var chat *chatSource
	if dir != "" {
		chat = &chatSource{record: record, api: api}
	}
	providers, err := providersOf(src, settings, keys, getenv, chat)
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
		key := keyOf(p.Env, getenv, keys)
		if id == provider.ChatGPT {
			key = record.key()
		}
		a := provider.NewAccount(id, p, key)
		s.Accounts = append(s.Accounts, Account{Account: a, Added: added})
		s.reach = append(s.reach, a)
	}
	s.problems = append(s.problems, unknownWires(settings)...)
	s.show, s.softCeilings, s.scenarios = settings.Show, settings.SoftCeilingTokens, settings.Scenarios
	s.Default = s.defaultOf(settings.Default)
	return s
}

// unknownWires are the problems of the models the models file gives a wire
// of their own that is unknown: a Run on such a model cannot be
// sent.
func unknownWires(settings Settings) []string {
	var problems []string
	for _, id := range slices.Sorted(maps.Keys(settings.Providers)) {
		named := settings.Providers[id].Models
		for _, name := range slices.Sorted(maps.Keys(named)) {
			if wire := named[name].Wire; wire != "" && !wire.Known() {
				problems = append(problems, fmt.Sprintf("%s: the model %s/%s names no known wire", contract.ModelsFile, id, name))
			}
		}
	}
	return problems
}

// readFiles reads the person's files of dir: the key file, the models file
// and the sign-in with ChatGPT. What cannot be read is a problem of s.
func (s *Setup) readFiles(dir string) (map[string]string, Settings, planRecord) {
	keys, err := readKeys(dir)
	if err != nil {
		s.problems = append(s.problems, err.Error())
	}
	settings, err := readSettings(dir)
	if err != nil {
		s.problems = append(s.problems, err.Error())
	}
	record, err := readPlan(dir)
	if err != nil {
		s.problems = append(s.problems, err.Error())
	}
	return keys, settings, record
}

// providersOf is every provider of src with the person's facts of the
// models file put over it, and the ChatGPT provider of chat when it is not
// nil. It asks src for the models of only the providers connected or added,
// and of OpenAI's while the person is signed in with ChatGPT.
func providersOf(src catalog.Source, settings Settings, keys map[string]string, getenv func(string) string, chat *chatSource) (map[string]catalog.Provider, error) {
	c, err := src.Lean(func(id string, p catalog.Provider) bool {
		_, added := settings.Providers[id]
		return added || keyOf(p.Env, getenv, keys) != "" || id == openAIProvider && chat != nil && chat.record.signedIn()
	})
	providers := maps.Clone(c.Providers)
	if providers == nil {
		providers = map[string]catalog.Provider{}
	}
	if chat != nil {
		providers[provider.ChatGPT] = chat.record.provider(chat.api, providers[openAIProvider].Models)
	}
	for id, p := range settings.Providers {
		if p.Key != "" {
			p.Env = append([]string{p.Key}, p.Env...)
		}
		providers[id] = providers[id].Over(p.Provider)
	}
	return providers, err
}

// chatSource is the sign-in with ChatGPT a Setup lists as a provider, on
// the plan's API at api.
type chatSource struct {
	record planRecord
	api    string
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

// Find finds a model by its whole ID. An ID with no known provider is the
// model of the first connected provider that has it, as a Session made
// before IDs named providers stored it.
func (s Setup) Find(id string) (provider.Found, bool) { return provider.Find(s.reach, id) }

// New returns the Model of a model ID and an effort, on its provider's wire,
// endpoint and key.
func (s Setup) New(id, effort string) (models.Model, error) { return provider.New(s.reach, id, effort) }

// Describe is what the Model of a model ID and an effort says of itself, and
// of an ID no provider has, its name and an unknown window.
func (s Setup) Describe(id, effort string) models.ModelConfig {
	return provider.Describe(s.reach, id, effort)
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
			out = append(out, infoOf(found))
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
		out = append(out, infoOf(a.Model(name)))
	}
	return out
}

// infoOf is the model as the catalog route lists it.
func infoOf(f provider.Found) contract.ModelInfo {
	return contract.ModelInfo{
		ID: f.ID, Name: cmp.Or(f.Model.Name, f.Name), Provider: cmp.Or(f.Account.Name, f.Account.ID),
		WindowTokens: f.Window, Efforts: f.Efforts, Rates: ratesOf(f.Rates), CacheMinutes: f.CacheMinutes,
	}
}

// ratesOf is the catalog's rates as the catalog route lists them.
func ratesOf(r *catalog.Rates) *contract.Rates {
	if r == nil {
		return nil
	}
	out := &contract.Rates{Prices: contract.Prices(r.Prices)}
	for _, t := range r.Tiers {
		out.Tiers = append(out.Tiers, contract.RateTier{AboveTokens: t.AboveTokens, Prices: contract.Prices(t.Prices)})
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
