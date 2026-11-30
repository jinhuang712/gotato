package harness

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/harness/provider"
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/host"
	"github.com/jinhuang712/gotato/profile"
)

// modelWindowTokens is the context window of the models DefaultModels offers.
const modelWindowTokens = 1_000_000

// modelCallDeadline bounds one model call of a Run.
const modelCallDeadline = 10 * time.Minute

// noDeadline turns a runtime deadline off.
const noDeadline = -1

// agentKey is the metadata key the Runner keeps a Session's AgentProfile in.
const agentKey = host.ReservedPrefix + "agent"

// profileSeparator joins a model and an effort into a profile name.
const profileSeparator = "@"

// DefaultModels are the models offered when Config.Models is empty.
var DefaultModels = []contract.ModelInfo{
	{ID: "claude-fable-5-2", Name: "Fable 5.2", WindowTokens: modelWindowTokens},
	{ID: "claude-opus-5-5", Name: "Opus 5.5", WindowTokens: modelWindowTokens},
	{ID: "claude-sonnet-5-5", Name: "Sonnet 5.5", WindowTokens: modelWindowTokens},
	{ID: "claude-haiku-5-5", Name: "Haiku 5.5", WindowTokens: modelWindowTokens},
}

// Efforts are the efforts a Run can use, least first.
var Efforts = []string{"low", "medium", "high", "xhigh", "max"}

// errNoKey refuses a Prompt when no API key is set.
var errNoKey = gotato.ErrorOf(gotato.ErrorCode(contract.CodeNoKey), "harness: no API key is set")

// profileName names the profile of a model and an effort.
func profileName(model, effort string) string { return model + profileSeparator + effort }

// parseProfile reads the model and the effort of a profile name.
func parseProfile(name string) (model, effort string) {
	model, effort, _ = strings.Cut(name, profileSeparator)
	return model, effort
}

// choose picks the model and effort of a Run: the Prompt's, else what the
// Session used last, else the defaults. It refuses one not offered.
func (h *Harness) choose(f facts, p contract.Prompt) (model, effort string, err error) {
	model = orDefault(p.Model, orDefault(f.model, h.defaultModel))
	effort = orDefault(p.Effort, orDefault(f.effort, h.defaultEffort))
	if !slices.ContainsFunc(h.models, func(m contract.ModelInfo) bool { return m.ID == model }) {
		return "", "", gotato.ErrorOf(gotato.CodeInvalidArgument, "harness: model "+model+" is not offered")
	}
	if !slices.Contains(Efforts, effort) {
		return "", "", gotato.ErrorOf(gotato.CodeInvalidArgument, "harness: unknown effort "+effort)
	}
	return model, effort, nil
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
// on the provider.
func (h *Harness) buildModel(model, effort string) (gotato.Model, error) {
	if h.cfg.NewModel != nil {
		return h.cfg.NewModel(model, effort)
	}
	return &providerModel{read: h.provider, name: model, effort: effort}, nil
}

// provided is the provider's Config as it stands, empty with no Provider.
func provided(cfg Config) provider.Config {
	if cfg.Provider == nil {
		return provider.Config{}
	}
	return cfg.Provider()
}

// provider is the provider's Config as it stands.
func (h *Harness) provider() provider.Config { return provided(h.cfg) }

// keySet reports whether a Prompt has a model to reach: Config.NewModel, or
// a key at the provider. The first time it finds a key that was missing, or
// misses one that was there, it tells every Client the catalog changed.
func (h *Harness) keySet() bool {
	set := h.cfg.NewModel != nil || h.provider().APIKey != ""
	h.mu.Lock()
	changed := set != h.keySeen
	h.keySeen = set
	h.mu.Unlock()
	if changed {
		h.hub.send(contract.NoticeCatalog)
	}
	return set
}

// providerModel is a profile's model on the provider. It reads the
// provider's Config on each call, so a key written while the Daemon runs
// serves the next Run.
type providerModel struct {
	read         func() provider.Config
	name, effort string

	mu    sync.Mutex
	built gotato.Model
	from  provider.Config
}

// Stream implements gotato.Model.
func (m *providerModel) Stream(ctx context.Context, request gotato.ModelRequest) (gotato.ModelStream, error) {
	current, err := m.current()
	if err != nil {
		return nil, err
	}
	return current.Stream(ctx, request)
}

// current is the Model of the provider's Config as it stands. It is built
// again only when the Config changed, so its connections are kept.
func (m *providerModel) current() (gotato.Model, error) {
	cfg := m.read()
	if cfg.APIKey == "" {
		// [CONTRACT] with no key a Session can still be created and listed; its
		// profile needs a model, and a Prompt is refused before it reaches it.
		return nil, errNoKey
	}
	cfg.Model, cfg.Effort = m.name, m.effort
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.built != nil && cfg == m.from {
		return m.built, nil
	}
	built, err := provider.New(cfg)
	if err != nil {
		return nil, err
	}
	m.built, m.from = built, cfg
	return built, nil
}

// Config implements gotato.Model.
func (m *providerModel) Config() gotato.ModelConfig { return provider.Describe(m.name, m.effort) }
