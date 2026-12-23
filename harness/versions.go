package harness

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// Versions are the workspace binding, folder instructions, rule files (by
// path), active always-on atomic rules (by key), and skills (by name) that a
// Run is given, each with a short version that changes with its text. A Session
// keeps those of its last Run in its metadata, so any Daemon sees what changed.
// The live text fields are carried in memory only for append-only notices and
// compaction rebases.
type Versions struct {
	Scope       string            `json:"scope,omitempty"`
	Workspace   string            `json:"workspace,omitempty"`
	Folders     string            `json:"folders,omitempty"`
	ContextHash string            `json:"context_hash,omitempty"`
	Rules       map[string]string `json:"rules,omitempty"`
	AtomicRules map[string]string `json:"atomic_rules,omitempty"`
	PathRules   map[string]string `json:"path_rules,omitempty"`
	Skills      map[string]string `json:"skills,omitempty"`
	Scenarios   string            `json:"scenarios,omitempty"`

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
	hasPrior bool
	before   Versions
}

// noteConfigChange emits the Session's initial or rebased workspace_context
// notice when the active Context tail holds no complete baseline, or
// append-only delta notices when workspace bindings, folder instructions, rule
// files, atomic rules or skills changed since given. Required notices are
// delivered before optional ones, already-pending identical notices are
// deduplicated on retry, and required version advances commit even if the
// delivery of a skill's fails.
func (h *Harness) noteConfigChange(ctx context.Context, id, given string) (string, error) {
	if h.cfg.Versions == nil {
		return "", nil
	}
	now := h.contextVersions(id)
	encoded, err := json.Marshal(now)
	if err != nil {
		return "", nil
	}
	tail, pending := h.recordTailAndPending(ctx, id)
	plan := planConfigLetters(id, given, string(encoded), tail, now)
	if err := h.sendRequiredLetters(ctx, pending, plan.required); err != nil {
		return "", err
	}
	committed := now
	if !h.sendOptionalLetters(ctx, pending, plan.skills) && plan.hasPrior {
		committed.Skills = plan.before.Skills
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

func (h *Harness) sendRequiredLetters(ctx context.Context, pending []core.PendingNotice, letters []postoffice.Letter) error {
	for _, letter := range letters {
		if hasPendingLetter(pending, letter) {
			continue
		}
		// [DATA-LOSS] fail admission if required workspace context or rules cannot be delivered.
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

func planConfigLetters(id, given, encoded string, tail []models.Message, now Versions) configPlan {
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
	if needsContext {
		if letter, ok := rebasedPathRuleLetter(id, tail, before, now); ok {
			plan.required = append(plan.required, letter)
		}
		if letter, ok := loadedSkillLetter(id, tail, before, now); ok {
			plan.skills = append(plan.skills, letter)
		}
		return plan
	}
	fillDeltaPlan(&plan, deltaInput{id: id, tail: tail, before: before, now: now})
	return plan
}

type deltaInput struct {
	id     string
	tail   []models.Message
	before Versions
	now    Versions
}

func fillDeltaPlan(plan *configPlan, in deltaInput) {
	scopeChanged := in.before.Workspace != in.now.Workspace
	if update := workspaceDelta(in.before, in.now); update != "" {
		plan.required = append(plan.required, postoffice.WorkspaceContext(in.id, update))
	}
	if letter, ok := ruleChangeLetter(in.id, in.tail, in.before, in.now); ok {
		plan.required = append(plan.required, letter)
	}
	skillLetter := incrementalSkillLetter
	if scopeChanged {
		skillLetter = loadedSkillLetter
	}
	if letter, ok := skillLetter(in.id, in.tail, in.before, in.now); ok {
		plan.skills = append(plan.skills, letter)
	}
}

// lastVersions are the encoded Versions of the Session's last Run, or none.
func (h *Harness) lastVersions(id string) string {
	f, _ := h.sessions.get(id)
	return f.versions
}

// incrementalSkillLetter tells of the skills that are new, and of those whose
// text tail holds and that are not the same any more.
func incrementalSkillLetter(id string, tail []models.Message, before, now Versions) (postoffice.Letter, bool) {
	loaded, diff := loadedSkills(tail), changes(before.Skills, now.Skills)
	var told []postoffice.SkillChange
	for _, name := range slices.Sorted(maps.Keys(diff)) {
		switch desc := now.SkillDescs[name]; {
		case loaded[name]:
			told = append(told, postoffice.SkillChange{Name: name, Kind: heldChange(diff[name])})
		case diff[name] == postoffice.ChangeAdded && desc != "":
			told = append(told, postoffice.SkillChange{Name: name, Kind: postoffice.ChangeAdded, Description: desc})
		}
	}
	return postoffice.SkillsChanged(id, told)
}

// heldChange is a change of a skill whose text the model holds: one that came
// back since is another than the one it holds.
func heldChange(kind postoffice.ChangeKind) postoffice.ChangeKind {
	if kind == postoffice.ChangeAdded {
		return postoffice.ChangeEdited
	}
	return kind
}

func ruleChangeLetter(id string, tail []models.Message, before, now Versions) (postoffice.Letter, bool) {
	var files []postoffice.InstructionsChange
	for path, kind := range changes(before.Rules, now.Rules) {
		files = append(files, postoffice.InstructionsChange{Path: path, Kind: kind, Content: now.RuleTexts[path]})
	}
	return postoffice.RulesChanged(id, files, mergeAtomicRuleChanges(tail, before, now))
}

func mergeAtomicRuleChanges(tail []models.Message, before, now Versions) []postoffice.RuleChange {
	byKey := map[string]postoffice.RuleChange{}
	for key, ch := range changes(before.AtomicRules, now.AtomicRules) {
		byKey[key] = postoffice.RuleChange{
			Key:  key,
			Kind: ch,
			Rule: now.AtomicRuleItems[key],
		}
	}
	applyActivatedPathRuleChanges(byKey, activePathRuleKeys(tail), before, now)
	out := make([]postoffice.RuleChange, 0, len(byKey))
	for _, key := range slices.Sorted(maps.Keys(byKey)) {
		out = append(out, byKey[key])
	}
	return out
}

func rebasedPathRuleLetter(id string, tail []models.Message, before, now Versions) (postoffice.Letter, bool) {
	activated := activePathRuleKeys(tail)
	if len(activated) == 0 {
		return postoffice.Letter{}, false
	}
	var atomicChanges []postoffice.RuleChange
	for _, key := range slices.Sorted(maps.Keys(activated)) {
		if _, promoted := now.AtomicRules[key]; promoted {
			continue
		}
		nowVer, stillPath := now.PathRules[key]
		switch {
		case !stillPath:
			atomicChanges = append(atomicChanges, postoffice.RuleChange{Key: key, Kind: postoffice.ChangeRemoved})
		case before.PathRules[key] != nowVer:
			atomicChanges = append(atomicChanges, postoffice.RuleChange{Key: key, Kind: postoffice.ChangeEdited, Rule: now.PathRuleItems[key]})
		}
	}
	return postoffice.RulesChanged(id, nil, atomicChanges)
}

func applyActivatedPathRuleChanges(byKey map[string]postoffice.RuleChange, activated map[string]bool, before, now Versions) {
	for key := range activated {
		if _, promoted := now.AtomicRules[key]; promoted {
			// Activated path rule became always-on: report as updated rather than removed + added.
			byKey[key] = postoffice.RuleChange{Key: key, Kind: postoffice.ChangeEdited, Rule: now.AtomicRuleItems[key]}
			continue
		}
		nowVer, stillPath := now.PathRules[key]
		if !stillPath {
			byKey[key] = postoffice.RuleChange{Key: key, Kind: postoffice.ChangeRemoved}
			continue
		}
		if before.PathRules[key] != nowVer {
			byKey[key] = postoffice.RuleChange{Key: key, Kind: postoffice.ChangeEdited, Rule: now.PathRuleItems[key]}
		}
	}
}

// loadedSkillLetter tells of the skills already loaded in tail that changed or
// were removed when a full workspace_context rebase runs.
func loadedSkillLetter(id string, tail []models.Message, before, now Versions) (postoffice.Letter, bool) {
	loaded, diff := loadedSkills(tail), changes(before.Skills, now.Skills)
	var told []postoffice.SkillChange
	for _, name := range slices.Sorted(maps.Keys(diff)) {
		if loaded[name] {
			told = append(told, postoffice.SkillChange{Name: name, Kind: heldChange(diff[name])})
		}
	}
	return postoffice.SkillsChanged(id, told)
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
	return contract.WorkspaceDelta(parts)
}

func folderBlockOrNone(foldersText string) string {
	if foldersText != "" {
		return foldersText
	}
	return contract.LineBlock("folder_instructions", "None.")
}

func skillsBlockOrNone(skillsText string) string {
	if skillsText != "" {
		return skillsText
	}
	return contract.LineBlock("skills", "None.")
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

// hasFullWorkspaceBaseline reports whether the active tail holds a complete
// workspace_context baseline rather than only incremental deltas.
func hasFullWorkspaceBaseline(messages []models.Message) bool {
	return lastFullWorkspaceContext(messages) != ""
}

func lastFullWorkspaceContext(messages []models.Message) string {
	for _, m := range slices.Backward(messages) {
		if m.Role == models.RoleNotice && m.Notice != nil && m.Notice.Kind == postoffice.NoticeWorkspaceContext {
			if text := models.TextOf(m); contract.IsFullWorkspaceContext(text) {
				return text
			}
		}
	}
	return ""
}

// changes names what differs between two sets of versions, and how.
func changes(before, now map[string]string) map[string]postoffice.ChangeKind {
	out := map[string]postoffice.ChangeKind{}
	for name, version := range now {
		old, had := before[name]
		switch {
		case !had:
			out[name] = postoffice.ChangeAdded
		case old != version:
			out[name] = postoffice.ChangeEdited
		}
	}
	for name := range before {
		if _, has := now[name]; !has {
			out[name] = postoffice.ChangeRemoved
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
