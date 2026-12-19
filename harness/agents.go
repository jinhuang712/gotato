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
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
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

// noteBefore writes the notices of the Run about to start on model, and first
// takes the Session back when the Prompt says to which message. It returns
// the Versions to keep with the Run, as noteConfigChange does.
func (h *Harness) noteBefore(ctx context.Context, id string, f facts, model string, p contract.Prompt) (versions string, err error) {
	closed := h.takeClosed(id)
	if p.Before != "" || p.After != "" {
		given, err := h.goBack(ctx, id, model, p)
		if err != nil {
			return "", err
		}
		return h.noteConfigChange(ctx, id, given), nil
	}
	for _, segment := range closed {
		// [LIMITATION] a letter that cannot be written is lost: the Recap and read_result still lead to the same facts.
		_ = h.sendClosed(ctx, id, segment)
	}
	h.noteLostStop(ctx, id, f)
	if f.forked {
		given, err := h.noteFork(ctx, id, model, p.Text)
		if err != nil {
			return "", err
		}
		return h.noteConfigChange(ctx, id, given), nil
	}
	if err := h.noteModelChange(ctx, id, f, model); err != nil {
		return "", err
	}
	return h.noteConfigChange(ctx, id, h.lastVersions(id)), nil
}

// noteModelChange tells the model of the Run about to start that the replies
// before it were written by another model, when the Session ran on one. The
// notice is kept in the Record and follows the prompt in the Context.
func (h *Harness) noteModelChange(ctx context.Context, id string, f facts, model string) error {
	wrote := ""
	if f.ran {
		wrote = f.model
	}
	letter, changed := postoffice.ModelChanged(id, wrote, model)
	if !changed {
		return nil
	}
	return h.office.Send(ctx, letter)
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

// registeredProfile is a profile as it was last registered: its model, the
// lower-effort model it uses for segment merges when one exists, the facts the
// model stated then, which chose its tools and Extensions, the soft ceiling the
// person stated for it, and the version of the MCP servers it installs.
type registeredProfile struct {
	model       models.Model
	mergeModel  models.Model
	mergeEffort string
	facts       models.ModelFacts
	softCeiling int
	mcp         mcpTools
}

// ensureProfile registers the profile of a model and an effort the first time
// it is named, and again when its model states other facts, the person
// another soft ceiling, or tools carries newer MCP servers than the profile
// was registered on, and returns its name. Each is as the person's files
// stand, so a fact written while the Daemon runs, such as that the model takes
// images, or an MCP server added, counts at the next Run.
func (h *Harness) ensureProfile(model, effort string, tools mcpTools) (string, error) {
	name := profileName(model, effort)
	h.mu.Lock()
	known, ok := h.registered[name]
	h.mu.Unlock()
	if !ok {
		built, err := h.buildModel(model, effort)
		if err != nil {
			return "", fmt.Errorf("harness: build the model %s: %w", name, err)
		}
		known.model = built
	}
	// [CONCURRENCY] the facts, soft ceiling and merge effort are read outside the lock: all read the person's files.
	facts, softCeiling := known.model.Config().Facts, h.models.SoftCeiling(model)
	var prev *registeredProfile
	if ok {
		prev = &known
	}
	mergeEffort, mergeModel := h.resolveMergeModel(model, effort, prev)
	h.mu.Lock()
	defer h.mu.Unlock()
	if now, ok := h.registered[name]; ok {
		// [CONCURRENCY] an admission that pinned the MCP servers before another registered newer ones never puts its older ones back.
		tools = newerTools(now.mcp, tools)
		if now.facts == facts && now.softCeiling == softCeiling && now.mergeEffort == mergeEffort && now.mcp.version == tools.version {
			return name, nil
		}
		known.model = now.model
		if now.mergeEffort == mergeEffort {
			mergeModel = now.mergeModel
		}
	}
	next := registeredProfile{
		model: known.model, mergeModel: mergeModel, mergeEffort: mergeEffort,
		facts: facts, softCeiling: softCeiling, mcp: tools,
	}
	if err := h.registerProfile(name, model, next); err != nil {
		return "", err
	}
	h.registered[name] = next
	return name, nil
}

// registerProfile installs the AgentProfile of name into the Runner's registry.
func (h *Harness) registerProfile(name, model string, reg registeredProfile) error {
	err := h.profiles.RegisterAgentProfileInline(profile.AgentProfile{
		Name:           name,
		Model:          reg.model,
		ModelName:      model,
		Tools:          h.toolsFor(reg.facts),
		ToolSets:       reg.mcp.sets,
		Extensions:     append(extensionsFor(reg.facts), segmentNoticePreparer{h: h}),
		ContextBuilder: h.cfg.ContextBuilder,
		Compact: compaction.Compactor{
			CompactPolicy: compaction.CompactPolicy{SoftCeilingTokens: reg.softCeiling},
			Builder:       harnessSegments{},
			Recap:         compaction.ModelRecap{MergeModel: reg.mergeModel, Timeout: modelCallDeadline},
		},
		RunTimeout: noDeadline,
		Limits:     &core.Limits{ToolCallDeadline: noDeadline, ModelCallDeadline: modelCallDeadline},
	})
	if err != nil {
		return fmt.Errorf("harness: register the profile %s: %w", name, err)
	}
	return nil
}

// resolveMergeModel builds or reuses the lowest-effort model for segment
// merges when model supports an effort below effort.
func (h *Harness) resolveMergeModel(model, effort string, known *registeredProfile) (string, models.Model) {
	mergeEffort := h.mergeEffort(model, effort)
	if known != nil && known.mergeEffort == mergeEffort {
		return mergeEffort, known.mergeModel
	}
	if mergeEffort == "" {
		return "", nil
	}
	built, err := h.buildModel(model, mergeEffort)
	if err != nil {
		return mergeEffort, nil
	}
	return mergeEffort, built
}

// mergeEffort is the lowest reasoning effort model supports below effort, or ""
// when effort is already the lowest or the model states no effort tiers.
func (h *Harness) mergeEffort(model, effort string) string {
	if effort == "" {
		return ""
	}
	provider, _, ok := strings.Cut(model, "/")
	if !ok {
		return ""
	}
	pm, ok := h.models.Provider(provider)
	if !ok {
		return ""
	}
	for _, m := range pm.Models {
		if m.ID == model && len(m.Efforts) > 0 {
			if m.Efforts[0] == effort {
				return ""
			}
			return m.Efforts[0]
		}
	}
	return ""
}

// newerTools is the newer of two sets of MCP servers.
func newerTools(a, b mcpTools) mcpTools {
	if a.version > b.version {
		return a
	}
	return b
}

// toolsFor returns the tools of an Agent on a model of facts: Config.Tools,
// then Config.ModelTools for the facts.
func (h *Harness) toolsFor(facts models.ModelFacts) []models.Tool {
	if h.cfg.ModelTools == nil {
		return h.cfg.Tools
	}
	return append(slices.Clone(h.cfg.Tools), h.cfg.ModelTools(facts)...)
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
