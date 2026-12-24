package accounts

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/problem"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/provider"
)

// newestShown is how many models of a connected provider are offered when
// the person names none.
const newestShown = 4

// setup is every provider and the person's choices, as their files stood when
// it was read. It changes nothing.
type setup struct {
	// providers are every provider, by ID.
	providers []provider.Account
	settings  settings
	// chosen is the model and effort a new conversation uses: the person's,
	// else the cheapest model offered. Its Model is empty when no provider is
	// connected.
	chosen choice
	// token is the access token of the sign-in with ChatGPT, "" without one.
	token string
	// problems and modelsFile are those of stated.
	problems   []contract.Problem
	modelsFile string
	// unknown and unknownKeys are those of stated.
	unknown, unknownKeys error
}

// newSetup puts what the person states over the catalog of src, whose models
// it asks for only of the providers connected, added or named by also. api is
// where the plan of ChatGPT is reached.
func newSetup(src catalog.Source, st stated, api string, also ...string) *setup {
	s := &setup{settings: st.settings, problems: st.problems, modelsFile: st.modelsFile, unknown: st.unknown, unknownKeys: st.unknownKeys}
	providers, err := providersOf(src, st, api, also)
	if err != nil {
		s.problems = append(s.problems, problem.Of("", err))
	}
	for _, id := range slices.Sorted(maps.Keys(providers)) {
		p := providers[id]
		if !p.Wire.Known() || p.Endpoint == "" {
			s.addFlawf("the provider %s names no known wire and endpoint", id)
			continue
		}
		key := st.keys.of(p.Env...)
		if id == provider.ChatGPT && st.signIn != nil {
			key = st.signIn.key()
			s.token = key
		}
		s.providers = append(s.providers, provider.NewAccount(id, p, key))
	}
	s.addFlaws()
	s.choose()
	return s
}

// addFlawf adds a problem of what the models file states.
func (s *setup) addFlawf(format string, args ...any) {
	s.problems = append(s.problems, contract.Problem{Path: s.modelsFile, Why: fmt.Sprintf(format, args...)})
}

// addFlaws adds the problems of what the models file states of providers: a
// model with an unknown wire of its own, to which no Run can be sent, and a
// key variable the key file cannot hold.
func (s *setup) addFlaws() {
	for _, id := range slices.Sorted(maps.Keys(s.settings.Providers)) {
		stated := s.settings.Providers[id]
		if stated.Key != "" && checkVariable(stated.Key) != nil {
			s.addFlawf("the provider %s keeps its key under %q, which is not a variable's name", id, stated.Key)
		}
		for _, name := range slices.Sorted(maps.Keys(stated.Models)) {
			if wire := stated.Models[name].Wire; wire != "" && !wire.Known() {
				s.addFlawf("the model %s/%s names no known wire", id, name)
			}
		}
	}
}

// providersOf is every provider of src with the facts of the models file put
// over it, and the ChatGPT provider when there is a directory for its sign-in.
// It asks src for the models of only the providers in use and of also, and of
// OpenAI's while the person is signed in with ChatGPT.
func providersOf(src catalog.Source, st stated, api string, also []string) (map[string]catalog.Provider, error) {
	c, err := src.Lean(func(id string, p catalog.Provider) bool {
		_, added := st.settings.Providers[id]
		return added || slices.Contains(also, id) || st.keys.of(p.Env...) != "" ||
			id == openAIProvider && st.signIn != nil && st.signIn.signedIn()
	})
	providers := maps.Clone(c.Providers)
	if providers == nil {
		providers = map[string]catalog.Provider{}
	}
	if st.signIn != nil {
		providers[provider.ChatGPT] = st.signIn.provider(api, providers[openAIProvider].Models)
	}
	for id, p := range st.settings.Providers {
		if p.Key != "" {
			p.Env = append([]string{p.Key}, p.Env...)
		}
		providers[id] = providers[id].Over(p.Provider)
	}
	return providers, err
}

// choose sets chosen: the person's default, else the cheapest model offered,
// with an effort the model takes. A choice of the person's that offers nothing
// is a problem. A choice that is not known is not made for them.
func (s *setup) choose() {
	if s.unknown != nil {
		return
	}
	if len(s.settings.Show) > 0 && len(s.shown()) == 0 && s.connected() {
		s.addFlawf("%s names only models of providers that are not connected, so the newest models of the connected ones are offered", keyShow)
	}
	stated := s.settings.Default
	found, ok := s.connectedModel(stated.Model)
	if !ok && stated.Model != "" {
		s.addFlawf("the default model %s is not offered", stated.Model)
	}
	if !ok {
		found, ok = s.find(cheapest(s.offered()))
	}
	if ok {
		s.chosen = choice{Model: found.ID, Effort: found.EffortOr(stated.Effort)}
	}
}

// connected reports whether any provider is connected.
func (s *setup) connected() bool { return slices.ContainsFunc(s.providers, provider.Account.Connected) }

// find finds a model by its whole ID. An ID with no known provider is the
// model of the first connected provider that has it, as a Session made
// before IDs named providers stored it.
func (s *setup) find(id string) (provider.Found, bool) { return provider.Find(s.providers, id) }

// connectedModel is the model of an ID on a provider that is connected.
func (s *setup) connectedModel(id string) (provider.Found, bool) {
	found, ok := s.find(id)
	return found, ok && found.Account.Connected()
}

// chosenModel is connectedModel for a Run. It is empty when no connected
// provider has the model, and an error when that is not known, or what the
// person states of the model is not.
func (s *setup) chosenModel(id string) (provider.Found, error) {
	if s.unknown != nil {
		return provider.Found{}, s.unknown
	}
	found, ok := s.connectedModel(id)
	if !ok {
		return provider.Found{}, s.unknownKeys
	}
	return found, nil
}

// offers reports whether a provider that is connected has the model of an ID.
func (s *setup) offers(id string) bool {
	_, ok := s.connectedModel(id)
	return ok
}

// known is the model of an ID, or the refusal of a change that names one no
// provider has.
func (s *setup) known(id string) (provider.Found, error) {
	found, ok := s.find(id)
	if !ok {
		return provider.Found{}, invalid("no provider has the model %s", id)
	}
	return found, nil
}

// shown are the models of connected providers that the person shows. It is
// empty when they name none, and also when the providers of all they name are
// not connected.
func (s *setup) shown() []contract.ModelInfo {
	var out []contract.ModelInfo
	for _, id := range s.settings.Show {
		if found, ok := s.connectedModel(id); ok {
			out = append(out, infoOf(found))
		}
	}
	return out
}

// offered are the models the selector offers: the ones shown, else the newest
// of each connected provider, newest first, and none while the person's choice
// is not known.
func (s *setup) offered() []contract.ModelInfo {
	if s.unknown != nil {
		return nil
	}
	out := s.shown()
	if len(out) > 0 {
		return out
	}
	for _, a := range s.providers {
		if a.Connected() {
			all := modelsOf(a)
			out = append(out, all[:min(newestShown, len(all))]...)
		}
	}
	return out
}

// shows reports whether the composer offers the model of a whole ID.
func (s *setup) shows(id string) bool {
	return slices.ContainsFunc(s.offered(), func(m contract.ModelInfo) bool { return m.ID == id })
}

// isDefault reports whether the model of a whole ID is the default the person
// states.
func (s *setup) isDefault(id string) bool {
	found, ok := s.connectedModel(s.settings.Default.Model)
	return ok && found.ID == id
}

// provider is the provider of an ID.
func (s *setup) provider(id string) (provider.Account, bool) {
	i := slices.IndexFunc(s.providers, func(a provider.Account) bool { return a.ID == id })
	if i < 0 {
		return provider.Account{}, false
	}
	return s.providers[i], true
}

// infos are every provider as the catalog route lists them.
func (s *setup) infos() []contract.ProviderInfo {
	out := make([]contract.ProviderInfo, len(s.providers))
	for i, a := range s.providers {
		out[i] = s.info(a)
	}
	return out
}

// info is a provider as the catalog route lists it. It is added when the
// person names it in the models file.
func (s *setup) info(a provider.Account) contract.ProviderInfo {
	_, added := s.settings.Providers[a.ID]
	return contract.ProviderInfo{ID: a.ID, Name: cmp.Or(a.Name, a.ID), Connected: a.Connected(), KeyVariable: a.KeyVariable(), Added: added}
}

// modelsOf are every model of a provider, newest first.
func modelsOf(a provider.Account) []contract.ModelInfo {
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
