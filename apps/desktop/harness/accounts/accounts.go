package accounts

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/provider"
)

// errNoProvider answers a change of a provider that does not exist.
var errNoProvider = models.ErrorOf(models.CodeNotFound, "harness: no such provider")

// errNoKey is the error of a model whose provider has no key.
var errNoKey = models.ErrorOf(models.ErrorCode(contract.CodeNoKey), "harness: no provider has a key")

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
}

// Accounts is the person's account as the harness asks for it: the
// providers and choices as the files stand on each call, the models built
// on them, and the changes of the files.
type Accounts struct {
	cfg     Config
	catalog *catalog.Store
}

// New returns the Accounts of cfg. It reads nothing yet.
func New(cfg Config) *Accounts {
	return &Accounts{cfg: cfg, catalog: catalog.NewStore(catalog.StoreConfig{Dir: cfg.CatalogDir, Source: cfg.CatalogSource})}
}

// read is the providers and the person's choices as their files stand,
// with the models of the providers in use and of the providers of also.
func (a *Accounts) read(also ...string) Setup {
	return Read(asking{store: a.catalog, also: also}, a.cfg.Dir, a.cfg.Getenv)
}

// asking is the catalog in use, which also gives the models of the
// providers of the IDs also names.
type asking struct {
	store *catalog.Store
	also  []string
}

// Lean is the catalog with the models of the providers keep accepts and of
// the providers of a.also.
func (a asking) Lean(keep func(id string, p catalog.Provider) bool) (catalog.Catalog, error) {
	return a.store.Lean(func(id string, p catalog.Provider) bool {
		return slices.Contains(a.also, id) || keep(id, p)
	})
}

// providerOf is the provider of a whole model ID, "" for an ID that names
// none.
func providerOf(model string) string {
	id, _, _ := strings.Cut(model, "/")
	return id
}

// Catalog is the providers, the models offered, the default and the
// problems of the person's files; KeySet reports whether a provider is
// connected.
func (a *Accounts) Catalog() contract.Catalog {
	s := a.read()
	return contract.Catalog{
		KeySet:        s.Connected(),
		Providers:     s.Providers(),
		Models:        s.Offered(),
		DefaultModel:  s.Default.Model,
		DefaultEffort: s.Default.Effort,
		Problems:      s.Problems(),
	}
}

// Provider is the provider of an ID with every model it has, which of them
// the composer offers, and the default model.
func (a *Accounts) Provider(id string) (contract.ProviderModels, bool) {
	s := a.read(id)
	account, ok := s.Account(id)
	if !ok {
		return contract.ProviderModels{}, false
	}
	answer := contract.ProviderModels{Provider: account.Info(), Models: []contract.ShownModel{}, DefaultModel: s.Default.Model}
	for _, m := range account.All() {
		answer.Models = append(answer.Models, contract.ShownModel{ModelInfo: m, Shown: s.Shows(m.ID)})
	}
	return answer, true
}

// Choose finds the model of an ID on a connected provider: its whole ID,
// the effort it is given (effort when it takes it, else its own), and
// whether it takes effort. ok is false when no connected provider has it.
func (a *Accounts) Choose(id, effort string) (model, chosen string, takes, ok bool) {
	found, ok := a.read().Find(id)
	if !ok || !found.Account.Connected() {
		return "", "", false, false
	}
	return found.ID, found.EffortOr(effort), found.Takes(effort), true
}

// Model is the model of a whole ID and an effort on its provider. It reads
// the providers and the person's files on each call, so a key written while
// the Daemon runs serves the next Run.
func (a *Accounts) Model(id, effort string) models.Model {
	return &providerModel{read: func() Setup { return a.read() }, id: id, effort: effort}
}

// Refresh fetches the catalog of providers again and makes it the one in
// use; on a failure the catalog in use stays as it was.
func (a *Accounts) Refresh(ctx context.Context) error {
	_, err := a.catalog.Refresh(ctx)
	return err
}

// SetKey writes the key of a variable to the key file.
func (a *Accounts) SetKey(variable, value string) error {
	return failureOf(SetKey(a.cfg.Dir, variable, value))
}

// RemoveKey removes a variable's key from the key file.
func (a *Accounts) RemoveKey(variable string) error {
	return failureOf(RemoveKey(a.cfg.Dir, variable))
}

// ShowModel shows a model in the composer, or stops showing it.
func (a *Accounts) ShowModel(m contract.ShowModel) error {
	return failureOf(a.read(providerOf(m.Model)).ShowModel(a.cfg.Dir, m))
}

// SetDefault makes a model the default of a new conversation.
func (a *Accounts) SetDefault(model string) error {
	return failureOf(a.read(providerOf(model)).SetDefault(a.cfg.Dir, model))
}

// AddProvider names a provider in the models file: the catalog's of p.ID
// when p has no name, else one of the person's own. It returns the provider
// as the catalog route lists it.
func (a *Accounts) AddProvider(p contract.NewProvider) (contract.ProviderInfo, error) {
	id, entry, err := a.entryOf(p)
	if err == nil {
		err = AddProvider(a.cfg.Dir, id, entry)
	}
	if err != nil {
		return contract.ProviderInfo{}, failureOf(err)
	}
	account, _ := a.read().Account(id)
	return account.Info(), nil
}

// entryOf is the ID and the models file's entry of a new provider: the
// catalog's, or one of the person's own.
func (a *Accounts) entryOf(p contract.NewProvider) (string, Entry, error) {
	if p.Name == "" {
		c, _ := a.catalog.Lean(nil)
		if _, ok := c.Providers[p.ID]; !ok {
			return "", Entry{}, errNoProvider
		}
		return p.ID, Entry{}, nil
	}
	id := slug(p.Name)
	if err := a.checkOwn(id, p); err != nil {
		return "", Entry{}, err
	}
	entry := Entry{Key: p.KeyVariable}
	entry.Name, entry.Wire, entry.Endpoint = p.Name, catalog.Wire(p.Wire), p.Endpoint
	entry.Models = map[string]catalog.Model{}
	for _, name := range p.Models {
		if name = strings.TrimSpace(name); name != "" {
			entry.Models[name] = catalog.Model{}
		}
	}
	return id, entry, nil
}

// checkOwn refuses a provider of the person's own that cannot be added
// under id: one with no name, a name taken, an unknown wire or an endpoint
// that is not a web address.
func (a *Accounts) checkOwn(id string, p contract.NewProvider) error {
	if id == "" {
		return invalid("the name has no letter or digit")
	}
	if _, taken := a.read().Account(id); taken {
		return invalid("a provider of that name exists")
	}
	if !catalog.Wire(p.Wire).Known() {
		return invalid("the wire is not one of the three")
	}
	u, err := url.Parse(p.Endpoint)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return invalid("the endpoint is not a web address")
	}
	return nil
}

// slug is a provider's ID made from its name: lower case, with a dash for
// each run of other characters.
func slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
			continue
		}
		dash = true
	}
	return b.String()
}

// invalid is the error of a request the Daemon refuses.
func invalid(why string) error {
	return models.ErrorOf(models.CodeInvalidArgument, "harness: "+why)
}

// failureOf is the runtime error of a failed change: a change the writers
// refuse is the caller's, and its words name no key.
func failureOf(err error) error {
	if errors.Is(err, ErrInvalid) {
		return models.ErrorOf(models.CodeInvalidArgument, err.Error())
	}
	return err
}

// providerModel is a profile's model on its provider. It reads the
// providers and the person's files on each call, so a key written while the
// Daemon runs serves the next Run.
type providerModel struct {
	read       func() Setup
	id, effort string

	mu    sync.Mutex
	built models.Model
	from  reached
}

// reached is what a built model depends on: how it is reached and what it
// says of itself. A change of either builds it again.
type reached struct {
	conn   provider.Conn
	window int
}

// Stream implements models.Model.
func (m *providerModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	current, err := m.current()
	if err != nil {
		return nil, err
	}
	return current.Stream(ctx, request)
}

// current is the Model as the files stand. It is built again only when
// they changed it, so its connections are kept.
func (m *providerModel) current() (models.Model, error) {
	s := m.read()
	found, ok := s.Find(m.id)
	if !ok || !found.Account.Connected() {
		// [CONTRACT] with no key a Session can still be created and listed; its
		// profile needs a model, and a Prompt is refused before it reaches it.
		return nil, errNoKey
	}
	now := reached{conn: found.Conn(), window: found.Window}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.built != nil && now == m.from {
		return m.built, nil
	}
	built, err := s.New(found.ID, m.effort)
	if err != nil {
		return nil, err
	}
	m.built, m.from = built, now
	return built, nil
}

// Config implements models.Model.
func (m *providerModel) Config() models.ModelConfig { return m.read().Describe(m.id, m.effort) }
