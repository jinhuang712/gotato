package local

import (
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/problem"
	"github.com/jinhuang712/gotato/harness/internal/refusal"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/harness/workspaces"
)

// localRules is the harness.RulesService of a desk: the rules in the person's
// configuration directory and in the folders they work in. It turns the scope a
// Client names into the folder that holds its rules, and leaves the rest to the
// rules package.
type localRules struct {
	globalDir string
	reg       *registry.Registry
	named     *workspaces.Store
}

func (r *localRules) List(workspace string) contract.AtomicRuleList {
	snap, err := r.reg.Current(workspace)
	if err != nil {
		return contract.AtomicRuleList{Workspace: workspace, Rules: []contract.AtomicRuleInfo{}, Problems: []contract.Problem{problem.Of("", err)}}
	}
	items := make([]contract.AtomicRuleInfo, len(snap.Rules))
	for i, rule := range snap.Rules {
		items[i] = rule.Info()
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
	if r.globalDir != "" {
		addRules(&list, rules.LayerGlobal, r.globalDir)
	}
	named, problems := r.namedPlaces()
	list.Problems = append(list.Problems, problems...)
	seen := map[string]bool{}
	for _, dir := range slices.Concat(named, folders) {
		if !seen[dir] {
			seen[dir] = true
			addRules(&list, rules.LayerWorkspace, dir)
		}
	}
	return list
}

// namedPlaces are the directories of the named Workspaces, then the folders they
// bind.
func (r *localRules) namedPlaces() (places []string, problems []contract.Problem) {
	spaces, problems := r.named.Scan()
	var bound []string
	for _, w := range spaces {
		places = append(places, w.Dir)
		bound = append(bound, boundDirs(w)...)
	}
	return append(places, bound...), problems
}

// addRules adds the rules that folder keeps to list.
func addRules(list *contract.AtomicRuleList, layer rules.Layer, folder string) {
	dir, err := rules.DirOf(layer, folder)
	if err != nil {
		list.Problems = append(list.Problems, problem.Of(folder, err))
		return
	}
	found, problems := dir.Scan()
	for _, rule := range found {
		list.Rules = append(list.Rules, rule.Info())
	}
	list.Problems = append(list.Problems, problems...)
}

func (r *localRules) Get(scope, workspace, slug string) (contract.AtomicRuleInfo, error) {
	dir, err := r.dir(scope, workspace)
	if err != nil {
		return contract.AtomicRuleInfo{}, err
	}
	return infoOf(dir.Get(slug))
}

func (r *localRules) Save(req contract.SaveRule) (contract.AtomicRuleInfo, error) {
	dir, err := r.dir(req.Scope, req.Workspace)
	if err != nil {
		return contract.AtomicRuleInfo{}, err
	}
	priority, err := rules.ParsePriority(req.Priority)
	if err != nil {
		return contract.AtomicRuleInfo{}, err
	}
	return infoOf(dir.Save(strings.TrimSpace(req.Slug), rules.RevisionOf(req.ExpectedRevision), rules.Rule{
		Description: strings.TrimSpace(req.Description),
		Required:    req.Required == nil || *req.Required,
		Priority:    priority,
		Enabled:     req.Enabled == nil || *req.Enabled,
		Paths:       slices.Clone(req.Paths),
		Body:        req.Body,
	}))
}

func (r *localRules) SetEnabled(slug string, req contract.SetRuleEnabled) (contract.AtomicRuleInfo, error) {
	if req.Enabled == nil {
		return contract.AtomicRuleInfo{}, refusal.Of(rules.ErrInvalid, "enabled is required")
	}
	dir, err := r.dir(req.Scope, req.Workspace)
	if err != nil {
		return contract.AtomicRuleInfo{}, err
	}
	return infoOf(dir.SetEnabled(slug, rules.RevisionOf(req.ExpectedRevision), *req.Enabled))
}

func (r *localRules) Delete(scope, workspace, slug string, expectedRevision *string) error {
	dir, err := r.dir(scope, workspace)
	if err != nil {
		return err
	}
	return dir.Delete(slug, rules.RevisionOf(expectedRevision))
}

func (r *localRules) dir(scope, workspace string) (rules.Dir, error) {
	return rules.DirFor(strings.TrimSpace(scope), r.globalDir, strings.TrimSpace(workspace))
}

func infoOf(r rules.Rule, err error) (contract.AtomicRuleInfo, error) {
	if err != nil {
		return contract.AtomicRuleInfo{}, err
	}
	return r.Info(), nil
}
