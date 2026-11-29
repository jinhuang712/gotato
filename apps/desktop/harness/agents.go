package harness

import (
	"context"
	"fmt"
	"slices"
	"strings"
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
	{ID: "claude-fable-5-2", WindowTokens: modelWindowTokens},
	{ID: "claude-opus-5-5", WindowTokens: modelWindowTokens},
	{ID: "claude-sonnet-5-5", WindowTokens: modelWindowTokens},
	{ID: "claude-haiku-5-5", WindowTokens: modelWindowTokens},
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

// buildModel is the model of a model and effort: Config.NewModel's, the
// provider's, or with no key one that refuses every call.
func (h *Harness) buildModel(model, effort string) (gotato.Model, error) {
	switch {
	case h.cfg.NewModel != nil:
		return h.cfg.NewModel(model, effort)
	case h.cfg.Provider.APIKey != "":
		cfg := h.cfg.Provider
		cfg.Model, cfg.Effort = model, effort
		return provider.New(cfg)
	default:
		// [CONTRACT] with no key a Session can still be created and listed; its
		// profile needs a model, and a Prompt is refused before it reaches it.
		return noKeyModel{name: model}, nil
	}
}

// noKeyModel stands for a model when no API key is set: every call fails.
type noKeyModel struct{ name string }

// Stream implements gotato.Model.
func (m noKeyModel) Stream(context.Context, gotato.ModelRequest) (gotato.ModelStream, error) {
	return nil, errNoKey
}

// Config implements gotato.Model.
func (m noKeyModel) Config() gotato.ModelConfig {
	return gotato.ModelConfig{Name: m.name, Facts: gotato.ModelFacts{Window: gotato.WindowTokens(modelWindowTokens)}}
}
