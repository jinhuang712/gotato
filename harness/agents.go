package harness

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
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

// maxParallelTools caps concurrent non-sequential tool calls in one Turn.
const maxParallelTools = 8

// cacheKeyKey is the metadata key the Runner keeps an inherited prompt cache key in.
const cacheKeyKey = host.ReservedPrefix + "cache_key"

// setup is the person's models as they stand.
type setup struct{ contract.Catalog }

// setup reads the person's models as they stand.
func (h *Harness) setup() setup { return setup{h.models.Catalog()} }

// choose picks the model and effort of a Run: the Prompt's, else what the
// Session used last, else the defaults. It refuses a model no connected
// provider has, and an effort the Prompt names that the model does not
// take; an effort it did not name becomes one the model takes. While it is not
// known what the person has, nothing is picked for them.
func (h *Harness) choose(s setup, f facts, p contract.Prompt) (model, effort string, err error) {
	id := cmp.Or(p.Model, f.model, s.DefaultModel)
	model, effort, err = h.models.Choose(id, cmp.Or(p.Effort, f.effort, s.DefaultEffort))
	if err != nil {
		return "", "", err
	}
	// Without Models the Harness has Config.NewModel, which takes an empty ID.
	if model == "" && h.cfg.Models != nil {
		if id == "" || !h.hasKey(s) {
			return "", "", errNoKey
		}
		return "", "", models.ErrorOf(models.CodeInvalidArgument, "harness: model "+id+" is not offered")
	}
	if p.Effort != "" && effort != p.Effort {
		return "", "", models.ErrorOf(models.CodeInvalidArgument, "harness: model "+id+" does not take the effort "+p.Effort)
	}
	return model, effort, nil
}

// noteBefore writes the notices of the Run about to start on run.model, and
// first takes the Session back when the Prompt says to which message. It
// returns the Versions to keep with the Run, as noteConfigChange does.
func (h *Harness) noteBefore(ctx context.Context, id string, run plannedRun) (versions string, err error) {
	given, err := h.noteWhatCameBefore(ctx, id, run)
	if err != nil {
		return "", err
	}
	return h.noteConfigChange(ctx, id, given)
}

// noteWhatCameBefore writes the notices of what became of the Session since its
// last Run, and returns the encoded Versions that the Messages above were written
// with.
func (h *Harness) noteWhatCameBefore(ctx context.Context, id string, run plannedRun) (given string, err error) {
	closed := h.sessions.takeClosed(id)
	if run.prompt.Before != "" || run.prompt.After != "" {
		return h.goBack(ctx, id, run.model, run.prompt)
	}
	for _, segment := range closed {
		// [LIMITATION] a letter that cannot be written is lost: the Recap and read_result still lead to the same facts.
		_ = h.sendClosed(ctx, id, segment)
	}
	h.noteLostStop(ctx, id, run.facts)
	if run.facts.forked {
		return h.noteFork(ctx, id, run.model, run.prompt.Text)
	}
	// The replies above are of the model of the last Run, once there was one.
	wrote := ""
	if run.facts.ran {
		wrote = run.facts.model
	}
	if err := h.noteModelChange(ctx, id, wrote, run.model); err != nil {
		return "", err
	}
	return h.lastVersions(id), nil
}

// noteLostStop writes the notice of a stopped Run that the Daemon which ended
// the Run did not write, because it stopped first. A Run that ended here is
// the watch's to tell. The caller holds the Session's reservation.
func (h *Harness) noteLostStop(ctx context.Context, id string, f facts) {
	here := h.sessions.lastEndedOf(id)
	if f.lostStop == "" || f.lostStop == here {
		return
	}
	letter, _ := postoffice.RunStopped(core.RunEnded{Header: core.NewHeader(models.SessionID(id), f.lostStop, 0), Status: core.RunStatusCanceled})
	// [LIMITATION] a letter the runtime refuses is dropped: it is not worth refusing the prompt for.
	_ = h.office.Send(ctx, letter)
}

// noteModelChange tells the model of the Run about to start that wrote, another
// model, wrote the replies above it. The notice is kept in the Record and follows
// the prompt in the Context.
func (h *Harness) noteModelChange(ctx context.Context, id, wrote, model string) error {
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
	whole, _, _ := h.models.Choose(model, "")
	return cmp.Or(whole, model)
}

// ensureProfile registers the profile of a model and an effort the first time
// it is named, and again when its model states other facts or the person
// another soft ceiling, and returns its name.
func (h *Harness) ensureProfile(model, effort string) (string, error) {
	name := contract.ProfileName(model, effort)
	known, ok := h.registered.lookup(name)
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
	next := registeredProfile{
		model: known.model, mergeModel: mergeModel, mergeEffort: mergeEffort,
		facts: facts, softCeiling: softCeiling,
	}
	if now, ok := h.registered.lookup(name); ok && now.upToDate(next) {
		return name, nil
	}
	// [CONCURRENCY] Config.ModelTools is the caller's code and may call the Harness, so no lock is held here. Two callers may both ask it; register keeps one.
	tools := h.toolsFor(facts)
	install := func(reg registeredProfile) error { return h.registerProfile(name, model, reg, tools) }
	if err := h.registered.register(name, next, install); err != nil {
		return "", err
	}
	return name, nil
}

// registerProfile installs the AgentProfile of name into the Runner's registry,
// with the tools toolsFor gave for the facts of reg. It runs under the lock of
// the profileBook, so it calls nothing of Config.
func (h *Harness) registerProfile(name, model string, reg registeredProfile, tools []models.Tool) error {
	err := h.profiles.RegisterAgentProfileInline(profile.AgentProfile{
		Name:           name,
		Model:          reg.model,
		ModelName:      model,
		Tools:          tools,
		PickSources:    []core.ToolSource{offeredSource{h: h}},
		Extensions:     append(extensionsFor(reg.facts), holdPreparer{h: h}, segmentLetterPreparer{h: h}, offerPreparer{h: h}, pathRulePreparer{h: h}),
		ContextBuilder: h.cfg.ContextBuilder,
		Compact: compaction.Compactor{
			CompactPolicy: compaction.CompactPolicy{SoftCeilingTokens: reg.softCeiling},
			Builder:       harnessSegments{nameWorkspace: h.nameWorkspace},
			Recap:         compaction.ModelRecap{MergeModel: reg.mergeModel, Timeout: modelCallDeadline},
		},
		RunTimeout: noDeadline,
		Limits: &core.Limits{
			ToolCallDeadline:  noDeadline,
			ModelCallDeadline: modelCallDeadline,
			MaxParallelTools:  maxParallelTools,
		},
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
		// The Agent's own model writes the merges, and with no merge effort noted the next Run tries this one again.
		return "", nil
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

// toolsFor returns the tools of an Agent on a model of facts: Config.Tools and
// Config.ModelTools for the facts.
func (h *Harness) toolsFor(facts models.ModelFacts) []models.Tool {
	out := slices.Clone(h.cfg.Tools)
	if h.cfg.ModelTools != nil {
		out = append(out, h.cfg.ModelTools(facts)...)
	}
	return out
}

// buildModel is the model of a model and effort: Config.NewModel's, or one
// on its provider.
func (h *Harness) buildModel(model, effort string) (models.Model, error) {
	if h.cfg.NewModel != nil {
		return h.cfg.NewModel(model, effort)
	}
	return h.models.Model(model, effort), nil
}

// hasKey reports whether a Prompt has a model to reach: Config.NewModel, or a
// connected provider.
func (h *Harness) hasKey(s setup) bool { return h.cfg.NewModel != nil || s.KeySet }

// toldCatalog is the person's models as the Clients were last told of them.
type toldCatalog struct {
	mu   sync.Mutex
	last contract.Catalog
}

// takes keeps now, and reports whether it says something else than before.
func (t *toldCatalog) takes(now contract.Catalog) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	// [CONCURRENCY] compared and kept in one step, so of two requests that find the same change one tells the Clients.
	changed := !reflect.DeepEqual(t.last, now)
	t.last = now
	return changed
}

// seeCatalog tells the Clients that the catalog changed when s, a reading of
// the person's models, says something else than they were told: a file was
// changed by hand, or a sign-in ended.
func (h *Harness) seeCatalog(s setup) {
	if h.told.takes(s.Catalog) {
		h.hub.send(contract.NoticeCatalog)
	}
}

// tellCatalog tells the Clients of a change of the catalog that was made here.
func (h *Harness) tellCatalog() {
	h.told.takes(h.setup().Catalog)
	h.hub.send(contract.NoticeCatalog)
}
