// Package accounts is a person's access to models: the providers they have a
// key for or are signed in to, and their choices among the models. It reads
// both from the files of their configuration directory, puts them over the
// catalog of providers, builds the models a Run asks for, and changes the
// files when the person changes a choice.
package accounts

import (
	"context"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/provider"
)

// Config is what an Accounts is built from.
type Config struct {
	// Dir is the person's configuration directory: its key file and models
	// file are read each time a model is needed. Empty reads no file.
	Dir string
	// Getenv reads the environment for the providers' keys. Nil is
	// os.Getenv.
	Getenv func(string) string
	// CatalogDir is where a refreshed catalog is kept. Empty keeps it in
	// memory.
	CatalogDir string
	// CatalogSource is the URL Refresh fetches. Empty is catalog.SourceURL.
	CatalogSource string
	// ChatGPT is where Sign in with ChatGPT and the plan's API are reached.
	// The zero value is OpenAI's.
	ChatGPT ChatGPTConfig
}

// Accounts is the person's account as the harness asks for it: the
// providers and choices as the files stand on each call, the models built
// on them, and the changes of the files. It is safe for concurrent use.
type Accounts struct {
	files   *files
	catalog *catalog.Store
	signIn  *signIn
}

// New returns the Accounts of cfg. It reads nothing yet.
func New(cfg Config) *Accounts {
	a := &Accounts{
		files:   filesIn(cfg.Dir, cfg.Getenv),
		catalog: catalog.NewStore(catalog.StoreConfig{Dir: cfg.CatalogDir, Source: cfg.CatalogSource}),
	}
	a.signIn = newSignIn(cfg.ChatGPT, a.files.signIn)
	return a
}

// read is the providers and the person's choices as their files stand, with
// the models of the providers in use and of the providers of also.
func (a *Accounts) read(also ...string) *setup {
	return newSetup(a.catalog, a.files.read(), a.signIn.openAI.api, also...)
}

// Catalog is the providers, the models offered, the default and the
// problems of the person's files; KeySet reports whether a provider is
// connected.
func (a *Accounts) Catalog() contract.Catalog {
	s := a.read()
	return contract.Catalog{
		KeySet:        s.connected(),
		Providers:     s.infos(),
		Models:        s.offered(),
		DefaultModel:  s.chosen.Model,
		DefaultEffort: s.chosen.Effort,
		Problems:      s.problems,
	}
}

// Refresh fetches the catalog of providers again and makes it the one in
// use; on a failure the catalog in use stays as it was.
func (a *Accounts) Refresh(ctx context.Context) error {
	_, err := a.catalog.Refresh(ctx)
	return err
}

// Provider is the provider of an ID with every model it has, which of them
// the composer offers, and the default model.
func (a *Accounts) Provider(id string) (contract.ProviderModels, bool) {
	s := a.read(id)
	p, ok := s.provider(id)
	if !ok {
		return contract.ProviderModels{}, false
	}
	answer := contract.ProviderModels{Provider: s.info(p), Models: []contract.ShownModel{}, DefaultModel: s.chosen.Model}
	for _, m := range modelsOf(p) {
		answer.Models = append(answer.Models, contract.ShownModel{ModelInfo: m, Shown: s.shows(m.ID)})
	}
	return answer, true
}

// Choose finds the model of an ID on a connected provider: its whole ID, and
// the effort it is given, which is effort when it takes it and else its own.
// The model is empty when no connected provider has it. The error is that of a
// file of the person's that was never read, so whether one has it is not known.
func (a *Accounts) Choose(id, effort string) (model, chosen string, err error) {
	found, err := a.read().chosenModel(id)
	if err != nil || found.ID == "" {
		return "", "", err
	}
	return found.ID, found.EffortOr(effort), nil
}

// Model is the model of a whole ID and an effort on its provider. It reads
// the providers and the person's files on each call, so a key written while
// the Daemon runs serves the next Run.
func (a *Accounts) Model(id, effort string) models.Model {
	return &providerModel{read: func() *setup { return a.read() }, signIn: a.signIn, id: id, effort: effort}
}

// SoftCeiling is the soft ceiling the person states for the model of an ID, in
// tokens: 0 states none, and a negative one turns it off.
func (a *Accounts) SoftCeiling(id string) int {
	s := a.read()
	if found, ok := s.find(id); ok {
		id = found.ID
	}
	return s.settings.SoftCeilingTokens[id]
}

// Scenarios are what the person states in the models file of the kinds of
// work a Session is spawned for, by name.
func (a *Accounts) Scenarios() map[string]contract.Scenario { return a.read().settings.Scenarios }

// Key is the key set in a variable of the environment or of the key file, or
// "". A key file that cannot be read is a problem of the Catalog.
func (a *Accounts) Key(variable string) string { return a.files.key(variable) }

// SignIn starts the sign-in of the provider of an ID, which only the ChatGPT
// provider has, and returns the URL the person opens. The sign-in goes on in
// the background, bounded by ctx and by the Timeout of its ChatGPTConfig, and
// finished is called once with its outcome: nil when the provider is connected.
func (a *Accounts) SignIn(ctx context.Context, id string, finished func(error)) (string, error) {
	if id != provider.ChatGPT {
		return "", errNoSignIn
	}
	return a.signIn.begin(ctx, finished)
}

// Close returns once no renewal of the sign-in with ChatGPT is under way, or
// with the end of ctx. The caller closes first what sends requests.
//
// [DATA-LOSS] a Daemon that ended in the middle of a renewal would lose the new refresh token, and the person their sign-in.
func (a *Accounts) Close(ctx context.Context) error { return a.signIn.settle(ctx) }
