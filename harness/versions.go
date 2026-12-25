package harness

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
)

type configPlan struct {
	required []postoffice.Letter
	skills   []postoffice.Letter
	hasPrior bool
	before   versions
}

// noteConfigChange emits the Session's initial or rebased workspace_context
// notice when the active Context tail holds no complete baseline, or
// append-only delta notices when workspace bindings, folder instructions, rule
// files, atomic rules or skills changed since given. Required notices are
// delivered before optional ones, already-pending identical notices are
// deduplicated on retry, and required version advances commit even if the
// delivery of a skill's fails.
func (h *Harness) noteConfigChange(ctx context.Context, id, given string) (string, error) {
	now, err := h.configOf(id)
	if err != nil || now.Snapshot == nil {
		return "", err
	}
	encoded, err := json.Marshal(now.versions)
	if err != nil {
		return "", err
	}
	tail, pending, err := h.recordTailAndPending(ctx, id)
	if err != nil {
		return "", err
	}
	plan := planConfigLetters(id, given, string(encoded), tail, now)
	if err := h.sendRequiredLetters(ctx, pending, plan.required); err != nil {
		return "", err
	}
	committed := now.versions
	if !h.sendOptionalLetters(ctx, pending, plan.skills) && plan.hasPrior {
		committed.Skills = plan.before.Skills
	}
	finalEncoded, err := json.Marshal(committed)
	if err != nil || string(finalEncoded) == h.lastVersions(id) {
		return "", err
	}
	return string(finalEncoded), nil
}

// recordTailAndPending reads what the model of a Session has in view after its
// Segments, and the notices that wait for its next Run.
func (h *Harness) recordTailAndPending(ctx context.Context, id string) ([]models.Message, []core.PendingNotice, error) {
	rec, err := h.openRecord(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return rec.Tail(), rec.PendingNotices(), nil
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
		if n.Message.Notice.Kind == letter.Kind && models.TextOf(n.Message) == letter.Text {
			return true
		}
	}
	return false
}

func planConfigLetters(id, given, encoded string, tail []models.Message, now runConfig) configPlan {
	var plan configPlan
	baseline := lastFullWorkspaceContext(tail)
	// A Session with no versions, such as a fork, may hold the context of
	// another Workspace.
	inherited := given == "" && baseline != now.context
	needsContext := now.context != "" && (baseline == "" || inherited)
	if needsContext {
		plan.required = append(plan.required, postoffice.WorkspaceContext(id, now.context))
	}
	change := configChange{id: id, tail: tail, now: now}
	if given == "" || given == encoded || json.Unmarshal([]byte(given), &change.before) != nil {
		return plan
	}
	plan.hasPrior, plan.before = true, change.before
	if needsContext {
		change.planRebased(&plan)
	} else {
		change.planDelta(&plan)
	}
	return plan
}

// configChange is what a Session's last Run was given and what its next one is,
// with the Messages its model has in view.
type configChange struct {
	id     string
	tail   []models.Message
	before versions
	now    runConfig
}

// planRebased adds what a whole workspace context, which goes out with it, does
// not tell: the changes of the path rules and the skills whose text tail holds.
func (c configChange) planRebased(plan *configPlan) {
	if letter, ok := postoffice.RulesChanged(c.id, nil, c.pathRules()); ok {
		plan.required = append(plan.required, letter)
	}
	if letter, ok := c.skillLetter(tellsNoNew); ok {
		plan.skills = append(plan.skills, letter)
	}
}

// planDelta adds what changed since the last Run, for a model that holds a whole
// workspace context.
func (c configChange) planDelta(plan *configPlan) {
	if update := c.workspaceDelta(); update != "" {
		plan.required = append(plan.required, postoffice.WorkspaceContext(c.id, update))
	}
	if letter, ok := c.ruleLetter(); ok {
		plan.required = append(plan.required, letter)
	}
	// The delta of another Workspace lists its skills.
	added := c.now.skillDescription
	if c.scopeChanged() {
		added = tellsNoNew
	}
	if letter, ok := c.skillLetter(added); ok {
		plan.skills = append(plan.skills, letter)
	}
}

// tellsNoNew describes no new skill: a whole text that goes out lists them.
func tellsNoNew(string) string { return "" }

// scopeChanged reports whether the Session is in another Workspace now, or in
// the same one with other words for it.
func (c configChange) scopeChanged() bool { return c.before.Workspace != c.now.versions.Workspace }

// lastVersions are the encoded versions of the Session's last Run, or none.
func (h *Harness) lastVersions(id string) string {
	f, _ := h.sessions.factsOf(id)
	return f.versions
}

// skillLetter tells of the skills whose text tail holds and that are not the same
// any more, and of the new ones that added describes.
func (c configChange) skillLetter(added func(name string) string) (postoffice.Letter, bool) {
	loaded, diff := loadedSkills(c.tail), changes(c.before.Skills, c.now.versions.Skills)
	var told []postoffice.SkillChange
	for _, name := range slices.Sorted(maps.Keys(diff)) {
		if loaded[name] {
			told = append(told, postoffice.SkillChange{Name: name, Kind: heldChange(diff[name])})
		} else if desc := added(name); diff[name] == postoffice.ChangeAdded && desc != "" {
			told = append(told, postoffice.SkillChange{Name: name, Kind: postoffice.ChangeAdded, Description: desc})
		}
	}
	return postoffice.SkillsChanged(c.id, told)
}

// heldChange is a change of a skill whose text the model holds: one that came
// back since is another than the one it holds.
func heldChange(kind postoffice.ChangeKind) postoffice.ChangeKind {
	if kind == postoffice.ChangeAdded {
		return postoffice.ChangeEdited
	}
	return kind
}

// ruleLetter tells of the rule files and the always-on rules that changed, and of
// the path rules that tail holds and that did.
func (c configChange) ruleLetter() (postoffice.Letter, bool) {
	var files []postoffice.InstructionsChange
	for path, kind := range changes(c.before.Rules, c.now.versions.Rules) {
		files = append(files, postoffice.InstructionsChange{Path: path, Kind: kind, Content: c.now.instructions(path)})
	}
	byKey := map[string]postoffice.RuleChange{}
	for key, kind := range changes(c.before.AtomicRules, c.now.versions.AtomicRules) {
		byKey[key] = postoffice.RuleChange{Key: key, Kind: kind, Rule: c.now.rule(key)}
	}
	for key := range activePathRuleKeys(c.tail) {
		if _, promoted := c.now.versions.AtomicRules[key]; promoted {
			// The model holds a rule that is always on now: it changed, and is not new.
			byKey[key] = postoffice.RuleChange{Key: key, Kind: postoffice.ChangeEdited, Rule: c.now.rule(key)}
		} else if change, changed := c.pathRule(key); changed {
			byKey[key] = change
		}
	}
	var told []postoffice.RuleChange
	for _, key := range slices.Sorted(maps.Keys(byKey)) {
		told = append(told, byKey[key])
	}
	return postoffice.RulesChanged(c.id, files, told)
}

// pathRules are the changes of the path rules that tail holds, but for those
// that are always on now, which a whole workspace context tells.
func (c configChange) pathRules() []postoffice.RuleChange {
	var told []postoffice.RuleChange
	for _, key := range slices.Sorted(maps.Keys(activePathRuleKeys(c.tail))) {
		if _, promoted := c.now.versions.AtomicRules[key]; promoted {
			continue
		}
		if change, changed := c.pathRule(key); changed {
			told = append(told, change)
		}
	}
	return told
}

// pathRule is how the path rule key changed, or false when it is as it was.
func (c configChange) pathRule(key string) (change postoffice.RuleChange, changed bool) {
	version, stays := c.now.versions.PathRules[key]
	switch {
	case !stays:
		return postoffice.RuleChange{Key: key, Kind: postoffice.ChangeRemoved}, true
	case c.before.PathRules[key] != version:
		return postoffice.RuleChange{Key: key, Kind: postoffice.ChangeEdited, Rule: c.now.rule(key)}, true
	}
	return postoffice.RuleChange{}, false
}

// workspaceDelta is what changed of the workspace context, or empty.
func (c configChange) workspaceDelta() string {
	before, now := c.before, c.now.versions
	var parts []string
	if c.scopeChanged() && c.now.WorkspaceSection != "" {
		parts = append(parts, c.now.WorkspaceSection)
	}
	if before.Folders != now.Folders {
		parts = append(parts, folderBlockOrNone(c.now.FoldersText))
	}
	if c.scopeChanged() && !maps.Equal(before.Skills, now.Skills) {
		parts = append(parts, skillsBlockOrNone(c.now.SkillsText))
	}
	if before.Scenarios != now.Scenarios && c.now.scenarios != "" {
		parts = append(parts, c.now.scenarios)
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

// lastFullWorkspaceContext is the text of the last whole workspace_context
// notice of messages, or empty when they hold none or only deltas.
func lastFullWorkspaceContext(messages []models.Message) string {
	for _, m := range slices.Backward(messages) {
		if m.Role == models.RoleNotice && m.Notice != nil && m.Notice.Kind == postoffice.LetterWorkspaceContext {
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
