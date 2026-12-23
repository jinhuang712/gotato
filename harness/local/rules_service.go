package local

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/proposals"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/harness/workspaces"
)

// localRules is the harness.RulesService of a desk: the rules in the person's
// configuration directory and in the folders they work in. It turns the scope a
// Client names into the folder that holds its rules, and leaves the rest to the
// Store.
type localRules struct {
	globalDir string
	store     *rules.Store
	reg       *registry.Registry
	named     *workspaces.Store
}

func (r *localRules) List(workspace string) contract.AtomicRuleList {
	snap, err := r.reg.Current(workspace)
	if err != nil {
		return contract.AtomicRuleList{Workspace: workspace, Rules: []contract.AtomicRuleInfo{}, Problems: []string{err.Error()}}
	}
	items := make([]contract.AtomicRuleInfo, len(snap.AtomicRules))
	for i, rule := range snap.AtomicRules {
		items[i] = proposals.RuleInfo(rule)
	}
	return contract.AtomicRuleList{
		Workspace: workspace,
		Rules:     items,
		Problems:  slices.Clone(snap.Problems),
	}
}

// Everywhere reads the folders themselves, without a Snapshot of each: no
// Session runs with what it lists.
func (r *localRules) Everywhere(folders []string) contract.AtomicRuleList {
	list := contract.AtomicRuleList{Rules: []contract.AtomicRuleInfo{}}
	read := func(layer rules.Layer, dir string) {
		found, problems := rules.ScanDir(layer, dir)
		for _, rule := range found {
			list.Rules = append(list.Rules, proposals.RuleInfo(rule))
		}
		list.Problems = append(list.Problems, problems...)
	}
	read(rules.LayerGlobal, r.globalDir)
	var places []string
	spaces, problems := r.named.Scan()
	list.Problems = append(list.Problems, problems...)
	for _, w := range spaces {
		places = append(places, w.Dir)
	}
	for _, w := range spaces {
		places = append(places, boundDirs(w)...)
	}
	seen := map[string]bool{}
	for _, dir := range slices.Concat(places, folders) {
		if !seen[dir] {
			seen[dir] = true
			read(rules.LayerWorkspace, dir)
		}
	}
	return list
}

func (r *localRules) Get(scope, workspace, slug string) (contract.AtomicRuleInfo, error) {
	layer, root, err := r.resolveScope(scope, workspace)
	if err != nil {
		return contract.AtomicRuleInfo{}, err
	}
	found, _, err := r.store.Get(layer, root, slug)
	if err != nil {
		return contract.AtomicRuleInfo{}, err
	}
	return proposals.RuleInfo(found), nil
}

func (r *localRules) Save(req contract.SaveRule) (contract.AtomicRuleInfo, error) {
	layer, root, err := r.resolveScope(req.Scope, req.Workspace)
	if err != nil {
		return contract.AtomicRuleInfo{}, err
	}
	required := true
	if req.Required != nil {
		required = *req.Required
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	saved, err := r.store.Save(rules.SaveRequest{
		Layer:            layer,
		RootDir:          root,
		Slug:             strings.TrimSpace(req.Slug),
		ExpectedRevision: req.ExpectedRevision,
		Rule: rules.Rule{
			Description: strings.TrimSpace(req.Description),
			Required:    required,
			Priority:    rules.Priority(strings.TrimSpace(req.Priority)),
			Enabled:     enabled,
			Paths:       slices.Clone(req.Paths),
			Body:        req.Body,
		},
	})
	if err != nil {
		return contract.AtomicRuleInfo{}, err
	}
	return proposals.RuleInfo(saved), nil
}

func (r *localRules) SetEnabled(slug string, req contract.SetRuleEnabled) (contract.AtomicRuleInfo, error) {
	if req.Enabled == nil {
		return contract.AtomicRuleInfo{}, fmt.Errorf("%w: enabled is required", rules.ErrInvalid)
	}
	layer, root, err := r.resolveScope(req.Scope, req.Workspace)
	if err != nil {
		return contract.AtomicRuleInfo{}, err
	}
	saved, err := r.store.SetEnabled(layer, root, slug, *req.Enabled, req.ExpectedRevision)
	if err != nil {
		return contract.AtomicRuleInfo{}, err
	}
	return proposals.RuleInfo(saved), nil
}

func (r *localRules) Delete(scope, workspace, slug string, expectedRevision *string) error {
	layer, root, err := r.resolveScope(scope, workspace)
	if err != nil {
		return err
	}
	return r.store.Delete(layer, root, slug, expectedRevision)
}

func (r *localRules) resolveScope(scope, workspace string) (rules.Layer, string, error) {
	switch strings.TrimSpace(scope) {
	case contract.RuleScopeGlobal:
		if r.globalDir == "" {
			return "", "", fmt.Errorf("%w: no global configuration directory is configured", rules.ErrInvalid)
		}
		return rules.LayerGlobal, r.globalDir, nil
	case contract.RuleScopeWorkspace:
		if workspace = strings.TrimSpace(workspace); workspace == "" {
			return "", "", fmt.Errorf("%w: workspace is required for workspace scope", rules.ErrInvalid)
		}
		return rules.LayerWorkspace, workspace, nil
	default:
		return "", "", fmt.Errorf("%w: unsupported scope %q (want global or workspace)", rules.ErrInvalid, scope)
	}
}
