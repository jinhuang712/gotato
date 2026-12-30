package accounts

import (
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
	"github.com/jinhuang712/gotato/models/catalog"
)

// The keys of the models file that a change writes.
const (
	keyDefault      = "default"
	keyShow         = "show"
	keyProviders    = "providers"
	keySoftCeilings = "soft_ceiling_tokens"
	keyScenarios    = "scenarios"

	// The keys of the default.
	keyModel  = "model"
	keyEffort = "effort"
)

// change lets edit change the models file. edit is given the setup of the text
// it changes, with the models of the provider of model beside those in use, so
// that a change another one overtook is judged by what the other wrote. The
// rest of the file stays as the person wrote it.
func (a *Accounts) change(model string, edit func(now *setup, doc *settingsfile.Document) error) error {
	return a.files.models().Change(func(doc *settingsfile.Document) error {
		s, err := settingsOf(doc)
		if err != nil {
			return err
		}
		return edit(newSetup(a.catalog, a.files.with(s, nil), a.signIn.openAI.api, providerOf(model)), doc)
	})
}

// providerOf is the provider of a whole model ID, "" for an ID that names
// none.
func providerOf(model string) string {
	id, _, _ := strings.Cut(model, "/")
	return id
}

// SetKey writes the key of a provider to the key file: it replaces the line of
// the provider's variable, or appends one, and keeps every other line as it is.
func (a *Accounts) SetKey(id, value string) error {
	value = strings.TrimSpace(value)
	// [SECURITY] a key with a line break would write lines of its own into the key file.
	if value == "" || strings.ContainsAny(value, "\r\n") {
		return invalid("a key is one line of text")
	}
	variables, err := a.variablesOf(id)
	if err != nil {
		return err
	}
	// The first variable counts before the others, wherever those are set.
	variable := variables[0]
	if err := a.notInEnvironment(variable); err != nil {
		return err
	}
	return a.changeKeys(func(text []byte) []byte { return withLine(text, variable, variable+"="+value) })
}

// RemoveKey removes the lines of every variable of a provider from the key file
// and keeps every other line as it is.
func (a *Accounts) RemoveKey(id string) error {
	variables, err := a.variablesOf(id)
	if err != nil {
		return err
	}
	if err := a.notInEnvironment(variables...); err != nil {
		return err
	}
	return a.changeKeys(func(text []byte) []byte {
		for _, variable := range variables {
			text = withLine(text, variable, "")
		}
		return text
	})
}

// variablesOf are the variables that a key of the provider is read from, the
// one that counts first in front, or the refusal of a provider that has none.
func (a *Accounts) variablesOf(id string) ([]string, error) {
	s := a.read(id)
	if s.unknown != nil {
		return nil, s.unknown
	}
	p, ok := s.provider(id)
	if !ok {
		return nil, errNoProvider
	}
	if len(p.Env) == 0 {
		return nil, invalid("the provider %s names no variable for its key", id)
	}
	return p.Env, checkVariable(p.Env[0])
}

// notInEnvironment refuses a change of the key file that would change nothing,
// since the environment sets one of variables.
func (a *Accounts) notInEnvironment(variables ...string) error {
	for _, variable := range variables {
		// [CONTRACT] a change that is answered as done is the one the next request uses.
		if a.files.getenv(variable) != "" {
			return invalid("%s is set in the environment, which counts before the key file", variable)
		}
	}
	return nil
}

// changeKeys lets edit change the text of the key file.
func (a *Accounts) changeKeys(edit func(text []byte) []byte) error {
	return a.files.keys().Edit(func(text []byte) ([]byte, error) { return edit(text), nil })
}

// withLine is the text of a key file with line in place of the variable's
// first line, or after the last line when it has none, and without its other
// lines. An empty line drops them all.
func withLine(text []byte, variable, line string) []byte {
	var out []string
	placed := line == ""
	for _, old := range lines(text) {
		if name, _, ok := keyLine(old); !ok || name != variable {
			out = append(out, old)
			continue
		}
		if !placed {
			out, placed = append(out, line), true
		}
	}
	if !placed {
		out = append(out, line)
	}
	if len(out) == 0 {
		return nil
	}
	return []byte(strings.Join(out, "\n") + "\n")
}

// lines are the lines of a file, with no empty last one.
func lines(raw []byte) []string {
	text := strings.TrimSuffix(string(raw), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// ShowModel shows a model in the composer, or stops showing it. When the
// models file names none that can be offered, the models offered now are named
// first, so that the others stay as they are. Neither the last model shown nor
// the default is hidden.
func (a *Accounts) ShowModel(m contract.ShowModel) error {
	return a.change(m.Model, func(now *setup, doc *settingsfile.Document) error {
		found, err := now.known(m.Model)
		if err != nil {
			return err
		}
		return writeShown(doc, now, contract.ShowModel{Model: found.ID, Shown: m.Shown})
	})
}

// writeShown shows or hides the model of m's whole ID in the models file.
func writeShown(doc *settingsfile.Document, now *setup, m contract.ShowModel) error {
	list := slices.Clone(now.settings.Show)
	if len(now.shown()) == 0 {
		for _, offered := range now.offered() {
			list = append(list, offered.ID)
		}
	}
	list = slices.DeleteFunc(list, func(entry string) bool {
		found, ok := now.find(entry)
		return entry == m.Model || ok && found.ID == m.Model
	})
	if m.Shown {
		list = append(list, m.Model)
	}
	if !m.Shown && now.shows(m.Model) {
		if err := mayHide(now, m.Model, list); err != nil {
			return err
		}
	}
	if len(list) == 0 {
		doc.Delete(keyShow)
		return nil
	}
	return doc.Set(list, keyShow)
}

// mayHide refuses to hide a model that must stay shown. left is the list as it
// is without the model.
func mayHide(now *setup, model string, left []string) error {
	switch {
	case !slices.ContainsFunc(left, now.offers):
		// [CONTRACT] a list that offers nothing means the newest of each provider, so it would show the model again, with others.
		return invalid("%s is the last model shown; show another one before hiding it", model)
	case now.isDefault(model):
		// [CONTRACT] a Client looks the default up among the models offered, for its efforts, its window and its price.
		return invalid("%s is the default model; make another one the default before hiding it", model)
	}
	return nil
}

// SetDefault makes a model the default of a new conversation, with the
// default's effort when the model takes it, and shows it in the composer. What
// else the person wrote in the default stays.
func (a *Accounts) SetDefault(model string) error {
	return a.change(model, func(now *setup, doc *settingsfile.Document) error {
		found, err := now.known(model)
		if err != nil {
			return err
		}
		if !now.shows(found.ID) {
			if err := writeShown(doc, now, contract.ShowModel{Model: found.ID, Shown: true}); err != nil {
				return err
			}
		}
		return writeDefault(doc, choice{Model: found.ID, Effort: found.EffortOr(now.chosen.Effort)})
	})
}

// writeDefault changes the two fields in place and checks what the next read will use.
func writeDefault(doc *settingsfile.Document, want choice) error {
	if err := doc.Set(want.Model, keyDefault, keyModel); err != nil {
		return err
	}
	if want.Effort == "" {
		doc.Delete(keyDefault, keyEffort)
	} else if err := doc.Set(want.Effort, keyDefault, keyEffort); err != nil {
		return err
	}
	edited, err := settingsOf(doc)
	if err != nil {
		return err
	}
	// [DATA-LOSS] JSON reads field names without regard to case, so a later spelling can hide the edit.
	if edited.Default != want {
		return invalid("conflicting default model or effort keys in %s. Keep one spelling of each", contract.ModelsFile)
	}
	return nil
}

// SetSoftCeiling states the soft ceiling of a model in the models file, and
// keeps those of the other models; 0 takes the model's away, and the key with
// the last one.
func (a *Accounts) SetSoftCeiling(c contract.SetSoftCeiling) error {
	return a.change(c.Model, func(now *setup, doc *settingsfile.Document) error {
		found, err := now.known(c.Model)
		if err != nil {
			return err
		}
		if c.Tokens == 0 {
			return dropNamed(doc, keySoftCeilings, found.ID)
		}
		return doc.Set(c.Tokens, keySoftCeilings, found.ID)
	})
}

// SetScenario changes the scenario of a name in the models file to what c
// states, and keeps the others and the keys the person wrote beside those of a
// scenario; one that states nothing is taken away, and the key with the last
// one.
func (a *Accounts) SetScenario(c contract.NamedScenario) error {
	return a.change(c.Model, func(now *setup, doc *settingsfile.Document) error {
		stated, err := now.scenario(c)
		if err != nil {
			return err
		}
		if stated == (contract.Scenario{}) {
			return dropNamed(doc, keyScenarios, c.Name)
		}
		return restate(doc, stated, keyScenarios, c.Name)
	})
}

// scenario is what c states, with the whole ID of its model, or the refusal of
// one that no spawn could use. The effort of a scenario with no model is
// judged at the spawn, by the model it runs on then.
func (s *setup) scenario(c contract.NamedScenario) (contract.Scenario, error) {
	stated := c.Scenario
	if c.Name == "" || strings.ContainsFunc(c.Name, unicode.IsSpace) {
		return stated, invalid("a scenario's name is one word")
	}
	if !slices.Contains([]string{"", contract.SpawnContextFresh, contract.SpawnContextFork}, c.Context) {
		return stated, invalid("a scenario's context is %s or %s", contract.SpawnContextFresh, contract.SpawnContextFork)
	}
	if c.Model == "" {
		return stated, nil
	}
	found, err := s.known(c.Model)
	if err != nil {
		return stated, err
	}
	if c.Effort != "" && !found.Takes(c.Effort) {
		return stated, invalid("the model %s does not take the effort %s", found.ID, c.Effort)
	}
	stated.Model = found.ID
	return stated, nil
}

// restate changes the scenario at path to what stated says, key by key.
func restate(doc *settingsfile.Document, stated contract.Scenario, path ...string) error {
	var was contract.Scenario
	if _, err := doc.Decode(&was, path...); err != nil {
		return err
	}
	before, now := statedKeys(was), statedKeys(stated)
	for key := range before {
		if _, kept := now[key]; !kept {
			doc.Delete(append(path, key)...)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(now)) {
		if now[key] == before[key] {
			continue
		}
		if err := doc.Set(now[key], append(path, key)...); err != nil {
			return err
		}
	}
	return nil
}

// statedKeys are the keys of a scenario in the models file that say something.
func statedKeys(c contract.Scenario) map[string]any {
	keys := map[string]any{}
	raw, _ := json.Marshal(c)
	_ = json.Unmarshal(raw, &keys)
	return keys
}

// dropNamed takes the value of a name away from those a key of the models file
// holds, and drops the key with the last of them.
func dropNamed(doc *settingsfile.Document, key, name string) error {
	doc.Delete(key, name)
	var left map[string]json.RawMessage
	found, err := doc.Decode(&left, key)
	if found && err == nil && len(left) == 0 {
		doc.Delete(key)
	}
	return err
}

// AddProvider names a provider in the models file: the catalog's of p.ID when
// p has no name, else one of the person's own. It returns the provider as the
// catalog route lists it. A provider of the catalog that is named already is
// left as it is.
func (a *Accounts) AddProvider(p contract.NewProvider) (contract.ProviderInfo, error) {
	id, added, err := a.entryOf(p)
	if err != nil {
		return contract.ProviderInfo{}, err
	}
	err = a.change("", func(now *setup, doc *settingsfile.Document) error {
		if _, taken := now.provider(id); taken && p.Name != "" {
			return invalid("a provider of that name exists")
		}
		if _, named := now.settings.Providers[id]; named {
			return nil
		}
		return doc.Set(added, keyProviders, id)
	})
	if err != nil {
		return contract.ProviderInfo{}, err
	}
	s := a.read()
	stands, _ := s.provider(id)
	return s.info(stands), nil
}

// entryOf is the ID and the models file's entry of a new provider: the
// catalog's, which states nothing, or one of the person's own.
func (a *Accounts) entryOf(p contract.NewProvider) (id string, e entry, err error) {
	if p.Name != "" {
		id = slug(p.Name)
		e, err = ownProvider(id, p)
		return id, e, err
	}
	c, _ := a.catalog.Lean(nil)
	if _, ok := c.Providers[p.ID]; !ok {
		return "", entry{}, errNoProvider
	}
	return p.ID, entry{}, nil
}

// ownProvider is the entry of a provider of the person's own under id, or the
// refusal of one that no model could be reached through.
func ownProvider(id string, p contract.NewProvider) (entry, error) {
	switch u, err := url.Parse(p.Endpoint); {
	case id == "":
		return entry{}, invalid("the name has no letter or digit")
	case !catalog.Wire(p.Wire).Known():
		return entry{}, invalid("unknown wire %q; choose one of %s, %s, %s, %s",
			p.Wire, catalog.WireAnthropicMessages, catalog.WireResponses, catalog.WireChatCompletions, catalog.WireGemini)
	case err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "":
		return entry{}, invalid("the endpoint is not a web address")
	}
	if p.KeyVariable != "" {
		if err := checkVariable(p.KeyVariable); err != nil {
			return entry{}, err
		}
	}
	own := entry{Key: p.KeyVariable, Name: p.Name, Wire: catalog.Wire(p.Wire), Endpoint: p.Endpoint, Models: map[string]catalog.Model{}}
	for _, name := range p.Models {
		if name = strings.TrimSpace(name); name != "" {
			own.Models[name] = catalog.Model{}
		}
	}
	return own, nil
}

// slug is a provider's ID made from its name: lower case, with a dash for
// each run of other characters.
func slug(name string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}), "-")
}
