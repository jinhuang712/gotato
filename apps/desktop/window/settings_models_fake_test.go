package window

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The fake Daemon answers the Models page's calls with nothing; the
// modelsDaemon below records them.

func (d *fakeDaemon) RefreshCatalog(ctx context.Context, workspace string) (contract.Catalog, error) {
	return d.Catalog(ctx, workspace)
}

func (d *fakeDaemon) Provider(_ context.Context, id string) (contract.ProviderModels, error) {
	return contract.ProviderModels{Provider: contract.ProviderInfo{ID: id, Name: id}}, nil
}

func (d *fakeDaemon) AddProvider(_ context.Context, p contract.NewProvider) (contract.ProviderInfo, error) {
	return contract.ProviderInfo{ID: p.ID, Name: p.ID, Added: true}, nil
}

func (d *fakeDaemon) SetKey(context.Context, string, string) error        { return nil }
func (d *fakeDaemon) RemoveKey(context.Context, string) error             { return nil }
func (d *fakeDaemon) ShowModel(context.Context, contract.ShowModel) error { return nil }
func (d *fakeDaemon) SetDefault(context.Context, string) error            { return nil }

func (d *fakeDaemon) SoftCeilings(context.Context) (contract.SoftCeilings, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sizeAsks = append(d.sizeAsks, false)
	return d.sizes, nil
}

func (d *fakeDaemon) SuggestSoftCeilings(context.Context) (contract.SoftCeilings, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sizeAsks = append(d.sizeAsks, true)
	return d.sizes, nil
}

func (d *fakeDaemon) SetSoftCeiling(_ context.Context, s contract.SetSoftCeiling) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stated = append(d.stated, s)
	return d.refuse
}

func (d *fakeDaemon) SignIn(context.Context, string) (contract.SignIn, error) {
	return contract.SignIn{State: contract.SignInPending}, nil
}

func (d *fakeDaemon) SignInState(context.Context, string) (contract.SignIn, error) {
	return contract.SignIn{State: contract.SignInPending}, nil
}

// modelsDaemon is a fake Daemon with providers, which records what the
// Models page asks of it. What it accepts holds from then on, as in a Daemon, or
// the next answer would take the change back.
type modelsDaemon struct {
	*fakeDaemon

	mu      sync.Mutex
	catalog contract.Catalog
	models  map[string][]contract.ShownModel
	calls   []string
	keys    []string
	added   []contract.NewProvider
	shown   []contract.ShowModel
	refused error
	unread  error
	// late holds back the refusal of a provider: its channel gets a value as
	// the request arrives, and the refusal goes out once it closes.
	late     map[string]chan struct{}
	refreshN int
}

// errNoSource is what a refresh fails with when the test says so.
var errNoSource = errors.New("catalog: fetch: the source answered 503")

// refusal is what every call the window makes on its own gets while the Daemon
// is away, so that none of them says it answers.
func (d *modelsDaemon) refusal() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.unread
}

func (d *modelsDaemon) Status(ctx context.Context) (contract.Status, error) {
	if err := d.refusal(); err != nil {
		return contract.Status{}, err
	}
	return d.fakeDaemon.Status(ctx)
}

func (d *modelsDaemon) Sessions(ctx context.Context) ([]contract.SessionInfo, error) {
	if err := d.refusal(); err != nil {
		return nil, err
	}
	return d.fakeDaemon.Sessions(ctx)
}

func (d *modelsDaemon) Catalog(context.Context, string) (contract.Catalog, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	c := d.catalog
	c.Providers = slices.Clone(c.Providers)
	return c, nil
}

func (d *modelsDaemon) RefreshCatalog(ctx context.Context, workspace string) (contract.Catalog, error) {
	d.mu.Lock()
	d.refreshN++
	refused := d.refused
	d.mu.Unlock()
	if refused != nil {
		return contract.Catalog{}, refused
	}
	return d.Catalog(ctx, workspace)
}

func (d *modelsDaemon) Provider(_ context.Context, id string) (contract.ProviderModels, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.unread; err != nil {
		if late := d.late[id]; late != nil {
			d.mu.Unlock()
			late <- struct{}{}
			<-late
			d.mu.Lock()
		}
		return contract.ProviderModels{}, err
	}
	out := contract.ProviderModels{DefaultModel: d.catalog.DefaultModel, Models: slices.Clone(d.models[id])}
	for _, p := range d.catalog.Providers {
		if p.ID == id {
			out.Provider = p
		}
	}
	return out, nil
}

func (d *modelsDaemon) AddProvider(_ context.Context, p contract.NewProvider) (contract.ProviderInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.added = append(d.added, p)
	id := p.ID
	if id == "" {
		id = "own"
	}
	for i := range d.catalog.Providers {
		if d.catalog.Providers[i].ID == id {
			d.catalog.Providers[i].Added = true
			return d.catalog.Providers[i], nil
		}
	}
	info := contract.ProviderInfo{ID: id, Name: p.Name, Added: true}
	d.catalog.Providers = append(d.catalog.Providers, info)
	return info, nil
}

func (d *modelsDaemon) SetKey(_ context.Context, provider, value string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.refuse != nil {
		return d.refuse
	}
	d.keys = append(d.keys, provider+"="+value)
	return nil
}

func (d *modelsDaemon) RemoveKey(_ context.Context, provider string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, "remove "+provider)
	return nil
}

func (d *modelsDaemon) ShowModel(_ context.Context, m contract.ShowModel) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.shown = append(d.shown, m)
	if d.refused != nil {
		return d.refused
	}
	for _, models := range d.models {
		for i := range models {
			if models[i].ID == m.Model {
				models[i].Shown = m.Shown
			}
		}
	}
	return nil
}

func (d *modelsDaemon) SetDefault(_ context.Context, model string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, "default "+model)
	if d.refused != nil {
		return d.refused
	}
	d.catalog.DefaultModel = model
	return nil
}

// locked runs fn under the fake's lock.
func (d *modelsDaemon) locked(fn func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	fn()
}

// sampleProviders are the providers the Models page's tests and snapshots
// show: two connected, one added with no key, and the rest of the catalog.
func sampleProviders() []contract.ProviderInfo {
	return []contract.ProviderInfo{
		{ID: "anthropic", Name: "Anthropic", Connected: true, KeyVariable: "ANTHROPIC_API_KEY", Added: true},
		{ID: "deepseek", Name: "DeepSeek", Connected: true, KeyVariable: "DEEPSEEK_API_KEY"},
		{ID: "openrouter", Name: "OpenRouter", KeyVariable: "OPENROUTER_API_KEY", Added: true},
		{ID: "openai", Name: "OpenAI", KeyVariable: "OPENAI_API_KEY"},
		{ID: "mistral", Name: "Mistral", KeyVariable: "MISTRAL_API_KEY"},
		{ID: "groq", Name: "Groq", KeyVariable: "GROQ_API_KEY"},
		{ID: "moonshot", Name: "Moonshot AI", KeyVariable: "MOONSHOT_API_KEY"},
	}
}

// sampleProviderModels are the models of the sample's Anthropic.
func sampleProviderModels() []contract.ShownModel {
	rates := func(in, out float64) *contract.Rates { return &contract.Rates{Input: in, Output: out} }
	return []contract.ShownModel{
		{ID: "anthropic/claude-haiku-5-5", Name: "Haiku 5.5", WindowTokens: 1_000_000, Rates: rates(0.10, 0.50), Shown: true},
		{ID: "anthropic/claude-sonnet-5-5", Name: "Sonnet 5.5", WindowTokens: 1_000_000, Rates: rates(2, 10), Shown: true},
		{ID: "anthropic/claude-opus-5-5", Name: "Opus 5.5", WindowTokens: 1_000_000, Rates: rates(4, 20)},
		{ID: "anthropic/claude-fable-5-2", Name: "Fable 5.2", WindowTokens: 1_000_000, Rates: rates(8, 40)},
		{ID: "anthropic/claude-sonnet-5", Name: "Sonnet 5", WindowTokens: 200_000, Rates: rates(2, 10)},
		{ID: "anthropic/claude-opus-5", Name: "Opus 5", WindowTokens: 200_000, Rates: rates(4, 20)},
		{ID: "anthropic/claude-haiku-4-5", Name: "Haiku 4.5", WindowTokens: 200_000, Rates: rates(1, 5)},
		{ID: "anthropic/claude-test", Name: "Test model"},
	}
}

// deepSeekModels are the models of the sample's DeepSeek.
func deepSeekModels() []contract.ShownModel {
	return []contract.ShownModel{
		{ID: "deepseek/deepseek-flash", Name: "DeepSeek Flash", WindowTokens: 128_000, Rates: &contract.Rates{Input: 0.14, Output: 0.28}, Shown: true},
		{ID: "deepseek/deepseek-pro", Name: "DeepSeek Pro", WindowTokens: 128_000, Rates: &contract.Rates{Input: 0.55, Output: 2.19}},
	}
}

// sampleSizes are where the sample's models offered compact: Sonnet past
// the size the person stated, Haiku past its default with a smaller one
// suggested, and DeepSeek Flash when nearly full.
func sampleSizes() contract.SoftCeilings {
	return contract.SoftCeilings{Compactions: 24, NeedsCompactions: 20, Models: []contract.SoftCeiling{
		{Model: "anthropic/claude-sonnet-5-5", Tokens: 250_000, Stated: true},
		{Model: "anthropic/claude-haiku-5-5", Tokens: 100_000, Suggested: &contract.SuggestedCeiling{Tokens: 300_000, CostLess: 0.062, TimeMore: 0.028, CompactionsMore: 0.32}},
		{Model: "deepseek/deepseek-flash"},
	}}
}

// modelsRigHeight is the height of the window of the Models page's tests.
const modelsRigHeight = 1400

// newModelsRig starts an App on a modelsDaemon, with Settings open on the
// Models page.
func newModelsRig(t *testing.T) (*rig, *modelsDaemon) {
	t.Helper()
	d := &modelsDaemon{
		fakeDaemon: &fakeDaemon{keySet: true, events: make(chan core.Event, 1), sizes: sampleSizes()},
		catalog:    contract.Catalog{KeySet: true, DefaultModel: "anthropic/claude-sonnet-5-5", Providers: sampleProviders()},
		models:     map[string][]contract.ShownModel{"anthropic": sampleProviderModels(), "deepseek": deepSeekModels()},
	}
	r := &rig{t: t, daemon: d.fakeDaemon, posts: make(chan func(), 256)}
	r.app = New(Config{Backend: d, Post: func(fn func()) { r.posts <- fn }, Home: "/Users/sam",
		OpenPath: func(string) {}})
	t.Cleanup(r.app.Close)
	// The window is tall enough to show the whole of the page, which scrolls.
	r.tt = ui.NewTesterWith(r.app.View, rigWidth, modelsRigHeight, ui.TesterOptions{Dark: true})
	r.app.Start()
	// Either answer says the Daemon is up: one that came later would say so
	// in the middle of a test.
	r.until("the catalog and the list load", func() bool { return r.app.catalog.heard() && r.app.convs.sessions.Peek() != nil })
	r.app.panes.showPage(pageModels)
	r.tt.Frame()
	r.until("the models load", func() bool { return r.app.models.read() == 2 })
	r.tt.Frame()
	return r, d
}

// read counts the providers whose models the page has.
func (m *modelsView) read() int {
	n := 0
	for _, models := range m.held.Peek() {
		if models.heard() {
			n++
		}
	}
	return n
}

// give has the page hold the models of the providers given, and no others.
func (m *modelsView) give(all ...contract.ProviderModels) {
	held := map[string]*mirror[contract.ProviderModels]{}
	for _, models := range all {
		held[models.Provider.ID] = m.modelsOf(models.Provider.ID)
		held[models.Provider.ID].hear(models)
	}
	m.held.Set(held)
}
