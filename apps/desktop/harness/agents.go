package harness

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/harness/accounts"
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/host"
	"github.com/jinhuang712/gotato/llm/catalog"
	"github.com/jinhuang712/gotato/llm/provider"
	"github.com/jinhuang712/gotato/profile"
)

// modelCallDeadline bounds one model call of a Run.
const modelCallDeadline = 10 * time.Minute

// noDeadline turns a runtime deadline off.
const noDeadline = -1

// agentKey is the metadata key the Runner keeps a Session's AgentProfile in.
const agentKey = host.ReservedPrefix + "agent"

// profileSeparator joins a model and an effort into a profile name.
const profileSeparator = "@"

// errNoKey refuses a Prompt when no provider is connected.
var errNoKey = gotato.ErrorOf(gotato.ErrorCode(contract.CodeNoKey), "harness: no provider has a key")

// profileName names the profile of a model and an effort.
func profileName(model, effort string) string { return model + profileSeparator + effort }

// parseProfile reads the model and the effort of a profile name.
func parseProfile(name string) (model, effort string) {
	model, effort, _ = strings.Cut(name, profileSeparator)
	return model, effort
}

// setup is the providers and the person's choices as their files stand,
// with the models of the providers in use and of the providers of also.
func (h *Harness) setup(also ...string) accounts.Setup {
	return accounts.Read(asking{store: h.catalog, also: also}, h.cfg.GlobalDir, h.cfg.Getenv)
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

// choose picks the model and effort of a Run: the Prompt's, else what the
// Session used last, else the defaults. It refuses a model no connected
// provider has, and an effort the Prompt names that the model does not
// take; an effort it did not name becomes one the model takes.
func (h *Harness) choose(s accounts.Setup, f facts, p contract.Prompt) (model, effort string, err error) {
	id := cmp.Or(p.Model, f.model, s.Default.Model)
	if id == "" {
		return "", "", errNoKey
	}
	found, ok := s.Find(id)
	if !ok || !found.Account.Connected() {
		return "", "", gotato.ErrorOf(gotato.CodeInvalidArgument, "harness: model "+id+" is not offered")
	}
	if p.Effort != "" && !found.Takes(p.Effort) {
		return "", "", gotato.ErrorOf(gotato.CodeInvalidArgument, "harness: model "+id+" does not take the effort "+p.Effort)
	}
	return found.ID, found.EffortOr(cmp.Or(p.Effort, f.effort, s.Default.Effort)), nil
}

// shownModel is a Session's model as the list names it: by its whole ID,
// also for a Session stored before IDs named providers.
func (h *Harness) shownModel(model string) string {
	if model == "" || strings.Contains(model, "/") {
		return model
	}
	if found, ok := h.setup().Find(model); ok {
		return found.ID
	}
	return model
}

// ensureProfile registers the profile of a model and an effort the first time
// it is named, and returns its name.
func (h *Harness) ensureProfile(model, effort string) (string, error) {
	name := profileName(model, effort)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.registered[name] {
		return name, nil
	}
	m, err := h.buildModel(model, effort)
	if err != nil {
		return "", fmt.Errorf("harness: build the model %s: %w", name, err)
	}
	err = h.profiles.RegisterAgentProfileInline(profile.AgentProfile{
		Name:           name,
		Model:          m,
		ModelName:      model,
		Tools:          h.cfg.Tools,
		ContextBuilder: h.cfg.ContextBuilder,
		RunTimeout:     noDeadline,
		Limits:         &gotato.CoreLimits{ToolCallDeadline: noDeadline, ModelCallDeadline: modelCallDeadline},
	})
	if err != nil {
		return "", fmt.Errorf("harness: register the profile %s: %w", name, err)
	}
	h.registered[name] = true
	return name, nil
}

// buildModel is the model of a model and effort: Config.NewModel's, or one
// on its provider.
func (h *Harness) buildModel(model, effort string) (gotato.Model, error) {
	if h.cfg.NewModel != nil {
		return h.cfg.NewModel(model, effort)
	}
	return &providerModel{read: func() accounts.Setup { return h.setup() }, id: model, effort: effort}, nil
}

// keySet reports whether a Prompt has a model to reach: Config.NewModel, or
// a connected provider. The first time it finds a key that was missing, or
// misses one that was there, it tells every Client the catalog changed.
func (h *Harness) keySet(s accounts.Setup) bool {
	set := h.cfg.NewModel != nil || s.Connected()
	h.mu.Lock()
	changed := set != h.keySeen
	h.keySeen = set
	h.mu.Unlock()
	if changed {
		h.hub.send(contract.NoticeCatalog)
	}
	return set
}

// providerModel is a profile's model on its provider. It reads the
// providers and the person's files on each call, so a key written while the
// Daemon runs serves the next Run.
type providerModel struct {
	read       func() accounts.Setup
	id, effort string

	mu    sync.Mutex
	built gotato.Model
	from  reached
}

// reached is what a built model depends on: how it is reached and what it
// says of itself. A change of either builds it again.
type reached struct {
	conn   provider.Conn
	window int
}

// Stream implements gotato.Model.
func (m *providerModel) Stream(ctx context.Context, request gotato.ModelRequest) (gotato.ModelStream, error) {
	current, err := m.current()
	if err != nil {
		return nil, err
	}
	return current.Stream(ctx, request)
}

// current is the Model as the files stand. It is built again only when
// they changed it, so its connections are kept.
func (m *providerModel) current() (gotato.Model, error) {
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

// Config implements gotato.Model.
func (m *providerModel) Config() gotato.ModelConfig { return m.read().Describe(m.id, m.effort) }
