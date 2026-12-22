package harness

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

const workspaceDeltaOpen = "<workspace_delta>"

// Versions are the workspace binding, folder instructions, rule files (by
// path), active always-on atomic rules (by key), and skills (by name) that a
// Run is given, each with a short version that changes with its text. A Session
// keeps those of its last Run in its metadata, so any Daemon sees what changed.
// The live text fields are carried in memory only for append-only notices and
// compaction rebases.
type Versions struct {
	Scope            string            `json:"scope,omitempty"`
	Workspace        string            `json:"workspace,omitempty"`
	Folders          string            `json:"folders,omitempty"`
	ContextHash      string            `json:"context_hash,omitempty"`
	Rules            map[string]string `json:"rules,omitempty"`
	AtomicRules      map[string]string `json:"atomic_rules,omitempty"`
	PathRules        map[string]string `json:"path_rules,omitempty"`
	Skills           map[string]string `json:"skills,omitempty"`
	Scenarios        string            `json:"scenarios,omitempty"`
	MCP              map[string]string `json:"mcp,omitempty"`
	RememberDisabled bool              `json:"remember_disabled,omitempty"`

	WorkspaceText   string                `json:"-"`
	FoldersText     string                `json:"-"`
	SkillsText      string                `json:"-"`
	ScenariosText   string                `json:"-"`
	ContextText     string                `json:"-"`
	RuleTexts       map[string]string     `json:"-"`
	AtomicRuleItems map[string]rules.Rule `json:"-"`
	PathRuleItems   map[string]rules.Rule `json:"-"`
	SkillDescs      map[string]string     `json:"-"`
}

type configPlan struct {
	required []postoffice.Letter
	skills   []postoffice.Letter
	mcp      []postoffice.Letter
	hasPrior bool
	before   Versions
}

// noteConfigChange emits the Session's initial or rebased workspace_context
// notice when the active Context tail holds no complete baseline, or
// append-only delta notices when workspace bindings, folder instructions, rule
// files, atomic rules, skills, experimental tools, or MCP servers changed since
// given. Required notices are delivered before optional ones, already-pending
// identical notices are deduplicated on retry, and required version advances
// commit even if optional skill/MCP delivery fails.
func (h *Harness) noteConfigChange(ctx context.Context, id, given string, mcpVersions map[string]string) (string, error) {
	if h.cfg.Versions == nil && h.cfg.MCP == nil && h.cfg.Experimental == nil {
		return "", nil
	}
	now := h.currentVersions(id, mcpVersions)
	encoded, err := json.Marshal(now)
	if err != nil {
		return "", nil
	}
	tail, pending := h.recordTailAndPending(ctx, id)
	plan := h.planConfigLetters(id, given, string(encoded), tail, now)
	if err := h.sendRequiredLetters(ctx, pending, plan.required); err != nil {
		return "", err
	}
	committed := now
	if !h.sendOptionalLetters(ctx, pending, plan.skills) && plan.hasPrior {
		committed.Skills = plan.before.Skills
	}
	if !h.sendOptionalLetters(ctx, pending, plan.mcp) && plan.hasPrior {
		committed.MCP = plan.before.MCP
	}
	finalEncoded, err := json.Marshal(committed)
	if err != nil || string(finalEncoded) == h.lastVersions(id) {
		return "", nil
	}
	return string(finalEncoded), nil
}

func (h *Harness) recordTailAndPending(ctx context.Context, id string) ([]models.Message, []core.PendingNotice) {
	if rec, err := h.openRecord(ctx, id); err == nil {
		return rec.Tail(), rec.PendingNotices()
	}
	doc, err := h.runner.Record(ctx, id)
	if err != nil {
		return nil, nil
	}
	return docTail(doc), nil
}

func (h *Harness) currentVersions(id string, mcpVersions map[string]string) Versions {
	now := h.contextVersions(id)
	now.MCP = mcpVersions
	now.RememberDisabled = h.isRememberTombstoned(id)
	return now
}

func (h *Harness) sendRequiredLetters(ctx context.Context, pending []core.PendingNotice, letters []postoffice.Letter) error {
	for _, letter := range letters {
		if hasPendingLetter(pending, letter) {
			continue
		}
		// [DATA-LOSS] fail admission if required workspace context, rules, or tool availability notices cannot be delivered.
		if err := h.office.Send(ctx, letter); err != nil {
			return err
		}
	}
	return nil
}

func (h *Harness) sendOptionalLetters(ctx context.Context, pending []core.PendingNotice, letters []postoffice.Letter) bool {
	for _, letter := range letters {
		if hasPendingLetter(pending, letter) {
			continue
		}
		if err := h.office.Send(ctx, letter); err != nil {
			return false
		}
	}
	return true
}

func hasPendingLetter(pending []core.PendingNotice, letter postoffice.Letter) bool {
	for _, n := range pending {
		if n.Kind == letter.Kind && n.Text == letter.Text {
			return true
		}
	}
	return false
}

func (h *Harness) planConfigLetters(id, given, encoded string, tail []models.Message, now Versions) configPlan {
	var plan configPlan
	hasBaseline := hasFullWorkspaceBaseline(tail)
	untrustedInherited := given == "" && len(tail) > 0 && lastFullWorkspaceContext(tail) != now.ContextText
	needsContext := now.ContextText != "" && (!hasBaseline || untrustedInherited)
	if needsContext {
		plan.required = append(plan.required, postoffice.WorkspaceContext(id, now.ContextText))
	}
	var before Versions
	if given == "" || given == encoded || json.Unmarshal([]byte(given), &before) != nil {
		return plan
	}
	plan.hasPrior, plan.before = true, before
	rememberFrozen := h.rememberFrozenState(id)
	if needsContext {
		plan.required = append(plan.required, rebasedPathRuleLetters(id, tail, before, now)...)
		plan.required = append(plan.required, toolDisabledLetters(id, before, now)...)
		plan.skills = loadedSkillLetters(id, tail, before, now)
		plan.mcp = postoffice.MCPChangeLetters(id, changes(before.MCP, now.MCP), h.mcpReach(id))
		return plan
	}
	h.fillDeltaPlan(&plan, deltaInput{
		id:             id,
		tail:           tail,
		before:         before,
		now:            now,
		rememberFrozen: rememberFrozen,
	})
	return plan
}

type deltaInput struct {
	id             string
	tail           []models.Message
	before         Versions
	now            Versions
	rememberFrozen string
}

func (h *Harness) fillDeltaPlan(plan *configPlan, in deltaInput) {
	scopeChanged := in.before.Workspace != in.now.Workspace
	if update := workspaceDelta(in.before, in.now); update != "" {
		plan.required = append(plan.required, postoffice.WorkspaceContext(in.id, update))
	}
	plan.required = append(plan.required, ruleChangeLetters(in.id, in.tail, in.before, in.now)...)
	plan.required = append(plan.required, toolAvailabilityDeltaLetters(in.id, in.before, in.now, in.rememberFrozen)...)
	if scopeChanged {
		plan.skills = loadedSkillLetters(in.id, in.tail, in.before, in.now)
	} else {
		plan.skills = incrementalSkillLetters(in.id, in.tail, in.before, in.now)
	}
	plan.mcp = postoffice.MCPChangeLetters(in.id, changes(in.before.MCP, in.now.MCP), h.mcpReach(in.id))
}

// lastVersions are the encoded Versions of the Session's last Run, or none.
func (h *Harness) lastVersions(id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if f := h.sessions[id]; f != nil {
		return f.versions
	}
	return ""
}

func incrementalSkillLetters(id string, tail []models.Message, before, now Versions) []postoffice.Letter {
	skills := changes(before.Skills, now.Skills)
	if len(skills) == 0 {
		return nil
	}
	loaded := loadedSkills(tail)
	var items []postoffice.SkillChange
	for _, name := range slices.Sorted(maps.Keys(skills)) {
		ch := skills[name]
		wasLoaded := loaded[name]
		desc := now.SkillDescs[name]
		if ch == postoffice.Added && !wasLoaded && desc == "" {
			continue
		}
		if ch != postoffice.Added && !wasLoaded {
			continue
		}
		items = append(items, postoffice.SkillChange{Name: name, Change: ch, Description: desc, WasLoaded: wasLoaded})
	}
	return postoffice.SkillChangeLetters(id, items)
}

func ruleChangeLetters(id string, tail []models.Message, before, now Versions) []postoffice.Letter {
	fileDiff := changes(before.Rules, now.Rules)
	var fileChanges []postoffice.FileRuleChange
	for _, path := range slices.Sorted(maps.Keys(fileDiff)) {
		fileChanges = append(fileChanges, postoffice.FileRuleChange{
			Path:    path,
			Change:  fileDiff[path],
			Content: now.RuleTexts[path],
		})
	}
	atomicChanges := mergeAtomicRuleChanges(tail, before, now)
	return postoffice.RuleChangeLetters(id, fileChanges, atomicChanges)
}

func mergeAtomicRuleChanges(tail []models.Message, before, now Versions) []postoffice.AtomicRuleChange {
	byKey := map[string]postoffice.AtomicRuleChange{}
	for key, ch := range changes(before.AtomicRules, now.AtomicRules) {
		byKey[key] = postoffice.AtomicRuleChange{
			Key:    key,
			Change: ch,
			Rule:   now.AtomicRuleItems[key],
		}
	}
	applyActivatedPathRuleChanges(byKey, activePathRuleKeys(tail), before, now)
	out := make([]postoffice.AtomicRuleChange, 0, len(byKey))
	for _, key := range slices.Sorted(maps.Keys(byKey)) {
		out = append(out, byKey[key])
	}
	return out
}

func rebasedPathRuleLetters(id string, tail []models.Message, before, now Versions) []postoffice.Letter {
	activated := activePathRuleKeys(tail)
	if len(activated) == 0 {
		return nil
	}
	var atomicChanges []postoffice.AtomicRuleChange
	for _, key := range slices.Sorted(maps.Keys(activated)) {
		if _, promoted := now.AtomicRules[key]; promoted {
			continue
		}
		nowVer, stillPath := now.PathRules[key]
		switch {
		case !stillPath:
			atomicChanges = append(atomicChanges, postoffice.AtomicRuleChange{Key: key, Change: postoffice.Removed})
		case before.PathRules[key] != nowVer:
			atomicChanges = append(atomicChanges, postoffice.AtomicRuleChange{Key: key, Change: postoffice.Changed, Rule: now.PathRuleItems[key]})
		}
	}
	return postoffice.RuleChangeLetters(id, nil, atomicChanges)
}

func applyActivatedPathRuleChanges(byKey map[string]postoffice.AtomicRuleChange, activated map[string]bool, before, now Versions) {
	for key := range activated {
		if _, promoted := now.AtomicRules[key]; promoted {
			// Activated path rule became always-on: report as updated rather than removed + added.
			byKey[key] = postoffice.AtomicRuleChange{Key: key, Change: postoffice.Changed, Rule: now.AtomicRuleItems[key]}
			continue
		}
		nowVer, stillPath := now.PathRules[key]
		if !stillPath {
			byKey[key] = postoffice.AtomicRuleChange{Key: key, Change: postoffice.Removed}
			continue
		}
		if before.PathRules[key] != nowVer {
			byKey[key] = postoffice.AtomicRuleChange{Key: key, Change: postoffice.Changed, Rule: now.PathRuleItems[key]}
		}
	}
}

// loadedSkillLetters returns skill_changed notices for skills already loaded in
// tail that changed or were removed when a full workspace_context rebase runs.
func loadedSkillLetters(id string, tail []models.Message, before, now Versions) []postoffice.Letter {
	skills := changes(before.Skills, now.Skills)
	if len(skills) == 0 {
		return nil
	}
	loaded := loadedSkills(tail)
	var items []postoffice.SkillChange
	for _, name := range slices.Sorted(maps.Keys(skills)) {
		if !loaded[name] {
			continue
		}
		items = append(items, postoffice.SkillChange{Name: name, Change: skills[name], WasLoaded: true})
	}
	return postoffice.SkillChangeLetters(id, items)
}

func toolDisabledLetters(id string, before, now Versions) []postoffice.Letter {
	if !before.RememberDisabled && now.RememberDisabled {
		return []postoffice.Letter{postoffice.ToolDisabled(id, contract.ToolRemember)}
	}
	return nil
}

func toolAvailabilityDeltaLetters(id string, before, now Versions, rememberFrozen string) []postoffice.Letter {
	if letters := toolDisabledLetters(id, before, now); len(letters) > 0 {
		return letters
	}
	if before.RememberDisabled && !now.RememberDisabled && rememberFrozen == rememberStateOn {
		return []postoffice.Letter{postoffice.ToolEnabled(id, contract.ToolRemember)}
	}
	return nil
}

func workspaceDelta(before, now Versions) string {
	scopeChanged := before.Workspace != now.Workspace
	var parts []string
	if scopeChanged && now.WorkspaceText != "" {
		parts = append(parts, now.WorkspaceText)
	}
	if before.Folders != now.Folders {
		parts = append(parts, folderBlockOrNone(now.FoldersText))
	}
	if scopeChanged && !maps.Equal(before.Skills, now.Skills) {
		parts = append(parts, skillsBlockOrNone(now.SkillsText))
	}
	if before.Scenarios != now.Scenarios && now.ScenariosText != "" {
		parts = append(parts, now.ScenariosText)
	}
	if len(parts) == 0 {
		return ""
	}
	// [CONTRACT] tag incremental deltas explicitly so compaction never mistakes a retained delta for a complete baseline.
	return workspaceDeltaOpen + "\n" + strings.Join(parts, "\n\n") + "\n</workspace_delta>"
}

func folderBlockOrNone(foldersText string) string {
	if foldersText != "" {
		return foldersText
	}
	return "<folder_instructions>\nNone.\n</folder_instructions>"
}

func skillsBlockOrNone(skillsText string) string {
	if skillsText != "" {
		return skillsText
	}
	return "<skills>\nNone.\n</skills>"
}

// docTail returns the uncompacted tail Messages of doc after its Segments.
func docTail(doc record.Document) []models.Message {
	prefix := 0
	for _, seg := range doc.Segments {
		prefix += len(seg.Messages)
	}
	if prefix >= len(doc.Messages) {
		return nil
	}
	return doc.Messages[prefix:]
}

func isFullWorkspaceBaseline(text string) bool {
	return strings.Contains(text, "<workspace>") && !strings.HasPrefix(text, workspaceDeltaOpen)
}

// hasFullWorkspaceBaseline reports whether the active tail holds a complete
// workspace_context baseline rather than only incremental deltas.
func hasFullWorkspaceBaseline(messages []models.Message) bool {
	return lastFullWorkspaceContext(messages) != ""
}

func lastFullWorkspaceContext(messages []models.Message) string {
	for _, m := range slices.Backward(messages) {
		if m.Role == models.RoleNotice && m.Notice != nil && m.Notice.Kind == postoffice.NoticeWorkspaceContext {
			if text := models.TextOf(m); isFullWorkspaceBaseline(text) {
				return text
			}
		}
	}
	return ""
}

// changes names what differs between two sets of versions, and how.
func changes(before, now map[string]string) map[string]postoffice.Change {
	out := map[string]postoffice.Change{}
	for name, version := range now {
		old, had := before[name]
		switch {
		case !had:
			out[name] = postoffice.Added
		case old != version:
			out[name] = postoffice.Changed
		}
	}
	for name := range before {
		if _, has := now[name]; !has {
			out[name] = postoffice.Removed
		}
	}
	return out
}

// loadedSkills names the skills whose text messages hold. A compaction takes
// the text out, and the model then loads the skill again by itself.
func loadedSkills(messages []models.Message) map[string]bool {
	loaded := map[string]bool{}
	for _, message := range messages {
		if result := message.ToolResult; result != nil && result.Status == models.ToolResultStatusOK && result.Metadata[contract.MetaSkill] != "" {
			loaded[result.Metadata[contract.MetaSkill]] = true
		}
	}
	return loaded
}
