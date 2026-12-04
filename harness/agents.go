package harness

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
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
var errNoKey = models.ErrorOf(models.ErrorCode(contract.CodeNoKey), "harness: no provider has a key")

// profileName names the profile of a model and an effort.
func profileName(model, effort string) string { return model + profileSeparator + effort }

// parseProfile reads the model and the effort of a profile name.
func parseProfile(name string) (model, effort string) {
	model, effort, _ = strings.Cut(name, profileSeparator)
	return model, effort
}

// setup is the person's models as they stand, and the default of a new
// conversation.
type setup struct {
	contract.Catalog
	// Default is the model and effort a new conversation uses. Its Model is
	// empty when no provider is connected.
	Default choice
}

// choice is a model and an effort.
type choice struct{ Model, Effort string }

// setup reads the person's models as they stand.
func (h *Harness) setup() setup {
	c := h.models.Catalog()
	return setup{Catalog: c, Default: choice{Model: c.DefaultModel, Effort: c.DefaultEffort}}
}

// choose picks the model and effort of a Run: the Prompt's, else what the
// Session used last, else the defaults. It refuses a model no connected
// provider has, and an effort the Prompt names that the model does not
// take; an effort it did not name becomes one the model takes.
func (h *Harness) choose(s setup, f facts, p contract.Prompt) (model, effort string, err error) {
	id := cmp.Or(p.Model, f.model, s.Default.Model)
	if id == "" {
		return "", "", errNoKey
	}
	model, effort, takes, ok := h.models.Choose(id, cmp.Or(p.Effort, f.effort, s.Default.Effort))
	if !ok {
		return "", "", models.ErrorOf(models.CodeInvalidArgument, "harness: model "+id+" is not offered")
	}
	if p.Effort != "" && !takes {
		return "", "", models.ErrorOf(models.CodeInvalidArgument, "harness: model "+id+" does not take the effort "+p.Effort)
	}
	return model, effort, nil
}

// noticeModelChanged is the kind of the notice that tells a model it took a
// conversation over from another.
const noticeModelChanged = "model_changed"

// noteModelChange tells the model of the Run about to start that the replies
// before it were written by another model, when the Session ran on one. The
// notice is kept in the Record and follows the prompt in the Context.
func (h *Harness) noteModelChange(ctx context.Context, id string, f facts, model string) error {
	if !f.ran || f.model == "" || f.model == model {
		return nil
	}
	text := "The model answering this conversation changed from " + f.model + " to " + model +
		". The replies above were written by " + f.model + ", which was shown the results of its tool calls in full; " +
		"a result may be shown differently now."
	_, err := h.runner.Notice(ctx, host.NoticeRequest{SessionID: id, Kind: noticeModelChanged, Text: text})
	return err
}

// shownModel is a Session's model as the list names it: by its whole ID,
// also for a Session stored before IDs named providers.
func (h *Harness) shownModel(model string) string {
	if model == "" || strings.Contains(model, "/") {
		return model
	}
	if whole, _, _, ok := h.models.Choose(model, ""); ok {
		return whole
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
		Tools:          h.toolsFor(m),
		Extensions:     extensionsFor(m),
		ContextBuilder: h.cfg.ContextBuilder,
		RunTimeout:     noDeadline,
		Limits:         &core.Limits{ToolCallDeadline: noDeadline, ModelCallDeadline: modelCallDeadline},
	})
	if err != nil {
		return "", fmt.Errorf("harness: register the profile %s: %w", name, err)
	}
	h.registered[name] = true
	return name, nil
}

// toolsFor returns the tools of an Agent on m: Config.Tools, then
// Config.ModelTools for its facts.
func (h *Harness) toolsFor(m models.Model) []models.Tool {
	if h.cfg.ModelTools == nil {
		return h.cfg.Tools
	}
	return append(slices.Clone(h.cfg.Tools), h.cfg.ModelTools(m.Config().Facts)...)
}

// buildModel is the model of a model and effort: Config.NewModel's, or one
// on its provider.
func (h *Harness) buildModel(model, effort string) (models.Model, error) {
	if h.cfg.NewModel != nil {
		return h.cfg.NewModel(model, effort)
	}
	return h.models.Model(model, effort), nil
}

// keySet reports whether a Prompt has a model to reach: Config.NewModel, or
// a connected provider. The first time it finds a key that was missing, or
// misses one that was there, it tells every Client the catalog changed.
func (h *Harness) keySet(s setup) bool {
	set := h.cfg.NewModel != nil || s.KeySet
	h.mu.Lock()
	changed := set != h.keySeen
	h.keySeen = set
	h.mu.Unlock()
	if changed {
		h.hub.send(contract.NoticeCatalog)
	}
	return set
}
