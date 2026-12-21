package harness

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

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
	Scope            string            `json:"scope,omitempty"`
	Workspace        string            `json:"workspace,omitempty"`
	Folders          string            `json:"folders,omitempty"`
	ContextHash      string            `json:"context_hash,omitempty"`
	Rules            map[string]string `json:"rules,omitempty"`
	AtomicRules      map[string]string `json:"atomic_rules,omitempty"`
	PathRules        map[string]string `json:"path_rules,omitempty"`
	Skills           map[string]string `json:"skills,omitempty"`
	MCP              map[string]string `json:"mcp,omitempty"`
	RememberDisabled bool              `json:"remember_disabled,omitempty"`

	WorkspaceText   string                `json:"-"`
	FoldersText     string                `json:"-"`
	SkillsText      string                `json:"-"`
	ContextText     string                `json:"-"`
	RuleTexts       map[string]string     `json:"-"`
	AtomicRuleItems map[string]rules.Rule `json:"-"`
	PathRuleItems   map[string]rules.Rule `json:"-"`
	SkillDescs      map[string]string     `json:"-"`
}

// noteConfigChange emits the Session's initial or rebased workspace_context
// notice when the active Context tail holds none, or append-only delta notices
// when workspace bindings, folder instructions, rule files, atomic rules,
// skills, or MCP servers changed since given. It returns the Versions to keep
// with the Run, or an error if delivering required workspace or rule notices
// fails. The caller holds the Session's reservation.
func (h *Harness) noteConfigChange(ctx context.Context, id, given string, mcpVersions map[string]string) (string, error) {
	if h.cfg.Versions == nil && h.cfg.MCP == nil && h.cfg.Experimental == nil {
		return "", nil
	}
	now := h.currentVersions(id, mcpVersions)
	encoded, err := json.Marshal(now)
	if err != nil {
		return "", nil
	}
	tail := h.recordTail(ctx, id)
	letters := h.pendingConfigLetters(id, given, string(encoded), tail, now)
	allSent, err := h.sendConfigLetters(ctx, letters)
	if err != nil {
		return "", err
	}
	if !allSent || string(encoded) == h.lastVersions(id) {
		return "", nil
	}
	return string(encoded), nil
}

func (h *Harness) currentVersions(id string, mcpVersions map[string]string) Versions {
	var now Versions
	if h.cfg.Versions != nil {
		now = h.cfg.Versions(models.SessionID(id))
	}
	now.MCP = mcpVersions
	now.RememberDisabled = h.isRememberTombstoned(id)
	return now
}

func (h *Harness) sendConfigLetters(ctx context.Context, letters []postoffice.Letter) (bool, error) {
	allSent := true
	for _, letter := range letters {
		if err := h.office.Send(ctx, letter); err != nil {
			// [DATA-LOSS] fail admission if required workspace context or rules cannot be delivered to the model.
			if isRequiredConfigNotice(letter.Kind) {
				return false, err
			}
			allSent = false
		}
	}
	return allSent, nil
}

func isRequiredConfigNotice(kind string) bool {
	return kind == postoffice.NoticeWorkspaceContext || kind == postoffice.NoticeRulesChanged || kind == postoffice.NoticeToolDisabled
}

func (h *Harness) recordTail(ctx context.Context, id string) []models.Message {
	doc, err := h.runner.Record(ctx, id)
	if err != nil {
		return nil
	}
	return docTail(doc)
}

func (h *Harness) pendingConfigLetters(id, given, encoded string, tail []models.Message, now Versions) []postoffice.Letter {
	var letters []postoffice.Letter
	hasBaseline := hasFullWorkspaceBaseline(tail)
	untrustedInherited := given == "" && len(tail) > 0 && lastWorkspaceContext(tail) != now.ContextText
	needsContext := now.ContextText != "" && (!hasBaseline || untrustedInherited)
	if needsContext {
		letters = append(letters, postoffice.WorkspaceContext(id, now.ContextText))
	}
	var before Versions
	if given == "" || given == encoded || json.Unmarshal([]byte(given), &before) != nil {
		return letters
	}
	if needsContext {
		letters = append(letters, rebasedPathRuleLetters(id, tail, before, now)...)
		letters = append(letters, loadedSkillLetters(id, tail, before, now)...)
		letters = append(letters, mcpChangeLetters(id, before.MCP, now.MCP)...)
		return append(letters, toolDisabledLetters(id, before, now)...)
	}
	return append(letters, h.configLetters(id, tail, before, now)...)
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

// configLetters are the append-only delta letters for what changed from before
// to now: workspace or folder-instruction changes, rule file edits (with new
// rule content), newly added skills, and changed or removed loaded skills.
func (h *Harness) configLetters(id string, tail []models.Message, before, now Versions) []postoffice.Letter {
	var letters []postoffice.Letter
	scopeChanged := before.Workspace != now.Workspace
	if update := workspaceDelta(before, now); update != "" {
		letters = append(letters, postoffice.WorkspaceContext(id, update))
	}
	letters = append(letters, ruleChangeLetters(id, tail, before, now)...)
	letters = append(letters, mcpChangeLetters(id, before.MCP, now.MCP)...)
	letters = append(letters, toolDisabledLetters(id, before, now)...)
	if scopeChanged {
		return append(letters, loadedSkillLetters(id, tail, before, now)...)
	}
	return append(letters, incrementalSkillLetters(id, tail, before, now)...)
}

func incrementalSkillLetters(id string, tail []models.Message, before, now Versions) []postoffice.Letter {
	skills := changes(before.Skills, now.Skills)
	if len(skills) == 0 {
		return nil
	}
	loaded := loadedSkills(tail)
	var letters []postoffice.Letter
	for _, name := range slices.Sorted(maps.Keys(skills)) {
		if letter, ok := skillDeltaLetter(id, name, skills[name], loaded[name], now.SkillDescs[name]); ok {
			letters = append(letters, letter)
		}
	}
	return letters
}

func skillDeltaLetter(id, name string, change postoffice.Change, wasLoaded bool, desc string) (postoffice.Letter, bool) {
	switch {
	case change == postoffice.Added && wasLoaded:
		// A loaded skill that is new was removed for a while and is back.
		return postoffice.SkillChanged(id, name, postoffice.Changed), true
	case change == postoffice.Added && desc != "":
		return postoffice.SkillAdded(id, name, desc), true
	case change != postoffice.Added && wasLoaded:
		return postoffice.SkillChanged(id, name, change), true
	default:
		return postoffice.Letter{}, false
	}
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
	var letters []postoffice.Letter
	for _, name := range slices.Sorted(maps.Keys(skills)) {
		if !loaded[name] {
			continue
		}
		change := skills[name]
		if change == postoffice.Added {
			change = postoffice.Changed
		}
		letters = append(letters, postoffice.SkillChanged(id, name, change))
	}
	return letters
}

func mcpChangeLetters(id string, before, now map[string]string) []postoffice.Letter {
	diff := changes(before, now)
	if len(diff) == 0 {
		return nil
	}
	letters := make([]postoffice.Letter, 0, len(diff))
	for _, server := range slices.Sorted(maps.Keys(diff)) {
		letters = append(letters, postoffice.MCPChanged(id, server, diff[server]))
	}
	return letters
}

func toolDisabledLetters(id string, before, now Versions) []postoffice.Letter {
	if !before.RememberDisabled && now.RememberDisabled {
		return []postoffice.Letter{postoffice.ToolDisabled(id, contract.ToolRemember)}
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
	return strings.Join(parts, "\n\n")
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

// hasFullWorkspaceBaseline reports whether the active tail holds a
// workspace_context notice carrying a <workspace> section rather than only a
// partial folder delta.
func hasFullWorkspaceBaseline(messages []models.Message) bool {
	for _, m := range slices.Backward(messages) {
		if m.Role == models.RoleNotice && m.Notice != nil && m.Notice.Kind == postoffice.NoticeWorkspaceContext {
			if strings.Contains(models.TextOf(m), "<workspace>") {
				return true
			}
		}
	}
	return false
}

func lastWorkspaceContext(messages []models.Message) string {
	for _, m := range slices.Backward(messages) {
		if m.Role == models.RoleNotice && m.Notice != nil && m.Notice.Kind == postoffice.NoticeWorkspaceContext {
			return models.TextOf(m)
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
