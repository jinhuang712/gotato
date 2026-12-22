package proposals

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/rules"
)

func validateAction(action string) error {
	switch action {
	case contract.ProposalActionCreate, contract.ProposalActionUpdate, contract.ProposalActionDisable:
		return nil
	default:
		return fmt.Errorf("%w: unsupported action %q (want create, update, or disable)", ErrInvalid, action)
	}
}

// proposedPaths validates the globs a model proposed. A glob that matches every
// file says that the rule holds everywhere, so the rule is always on: as a
// path-scoped rule it would stay out of a conversation that touches no file.
func proposedPaths(paths []string) ([]string, error) {
	out, err := validatePaths(paths)
	if err != nil {
		return nil, err
	}
	for _, pat := range out {
		if pat == "*" || pat == "**" || pat == "**/*" {
			return nil, nil
		}
	}
	return out, nil
}

func buildProposalCandidate(ruleStore *rules.Store, globalDir string, req EnqueueRequest) (contract.RuleProposal, error) {
	if err := validateAction(req.Args.Action); err != nil {
		return contract.RuleProposal{}, err
	}
	slug := strings.TrimSpace(req.Args.ID)
	if err := rules.ValidSlug(slug); err != nil {
		return contract.RuleProposal{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	layer, rootDir, err := resolveTarget(req.Args.Scope, globalDir, req.Workspace)
	if err != nil {
		return contract.RuleProposal{}, err
	}
	return fillProposalFromDisk(ruleStore, req, layer, rootDir, slug)
}

func fillProposalFromDisk(ruleStore *rules.Store, req EnqueueRequest, layer rules.Layer, rootDir, slug string) (contract.RuleProposal, error) {
	now := time.Now().UTC()
	ws := req.Workspace
	if strings.TrimSpace(ws) == "" {
		ws = ""
	}
	base := contract.RuleProposal{
		ID:        newProposalID(),
		SessionID: req.SessionID,
		Workspace: ws,
		Scope:     req.Args.Scope,
		Slug:      slug,
		Action:    req.Args.Action,
		Status:    contract.ProposalStatusPending,
		Reason:    strings.TrimSpace(req.Args.Reason),
		CreatedAt: now,
		UpdatedAt: now,
	}
	switch req.Args.Action {
	case contract.ProposalActionCreate:
		return fillCreateProposal(ruleStore, base, req.Args, layer, rootDir)
	case contract.ProposalActionUpdate:
		return fillUpdateProposal(ruleStore, base, req.Args, layer, rootDir)
	default:
		return fillDisableProposal(ruleStore, base, layer, rootDir)
	}
}

func fillCreateProposal(ruleStore *rules.Store, base contract.RuleProposal, args contract.RememberArgs, layer rules.Layer, rootDir string) (contract.RuleProposal, error) {
	if _, _, err := ruleStore.Get(layer, rootDir, base.Slug); err == nil {
		return contract.RuleProposal{}, fmt.Errorf("%w: rule %q already exists in %s; use action \"update\"", ErrConflict, base.Slug, base.Scope)
	} else if !errors.Is(err, rules.ErrNotFound) {
		return contract.RuleProposal{}, err
	}
	body := strings.TrimSpace(args.Body)
	if body == "" {
		return contract.RuleProposal{}, fmt.Errorf("%w: body is required for create", ErrInvalid)
	}
	priority, err := normalizePriority(args.Priority)
	if err != nil {
		return contract.RuleProposal{}, err
	}
	paths, err := proposedPaths(args.Paths)
	if err != nil {
		return contract.RuleProposal{}, err
	}
	reqFlag := true
	if args.Required != nil {
		reqFlag = *args.Required
	}
	missing := ""
	enabled := true
	base.Description = strings.TrimSpace(args.Description)
	base.Required = reqFlag
	base.Priority = string(priority)
	base.Enabled = &enabled
	base.Paths = paths
	base.Body = body
	base.ExpectedRevision = &missing
	return base, nil
}

func fillUpdateProposal(ruleStore *rules.Store, base contract.RuleProposal, args contract.RememberArgs, layer rules.Layer, rootDir string) (contract.RuleProposal, error) {
	cur, rev, err := ruleStore.Get(layer, rootDir, base.Slug)
	if errors.Is(err, rules.ErrNotFound) {
		return contract.RuleProposal{}, fmt.Errorf("%w: rule %q does not exist in %s; use action \"create\"", ErrNotFound, base.Slug, base.Scope)
	}
	if err != nil {
		return contract.RuleProposal{}, err
	}
	body := strings.TrimSpace(args.Body)
	if body == "" {
		return contract.RuleProposal{}, fmt.Errorf("%w: body is required for update", ErrInvalid)
	}
	priority := cur.Priority
	if strings.TrimSpace(args.Priority) != "" {
		priority, err = normalizePriority(args.Priority)
		if err != nil {
			return contract.RuleProposal{}, err
		}
	}
	paths := slices.Clone(cur.Paths)
	if args.Paths != nil {
		paths, err = proposedPaths(args.Paths)
		if err != nil {
			return contract.RuleProposal{}, err
		}
	}
	reqFlag := cur.Required
	if args.Required != nil {
		reqFlag = *args.Required
	}
	desc := cur.Description
	if strings.TrimSpace(args.Description) != "" {
		desc = strings.TrimSpace(args.Description)
	}
	enabled := cur.Enabled
	base.Description = desc
	base.Required = reqFlag
	base.Priority = string(priority)
	base.Enabled = &enabled
	base.Paths = paths
	base.Body, base.Was = body, cur.Body
	base.ExpectedRevision = &rev
	return base, nil
}

func fillDisableProposal(ruleStore *rules.Store, base contract.RuleProposal, layer rules.Layer, rootDir string) (contract.RuleProposal, error) {
	cur, rev, err := ruleStore.Get(layer, rootDir, base.Slug)
	if errors.Is(err, rules.ErrNotFound) {
		return contract.RuleProposal{}, fmt.Errorf("%w: rule %q does not exist in %s", ErrNotFound, base.Slug, base.Scope)
	}
	if err != nil {
		return contract.RuleProposal{}, err
	}
	if !cur.Enabled {
		return contract.RuleProposal{}, fmt.Errorf("%w: rule %q in %s is already disabled", ErrConflict, base.Slug, base.Scope)
	}
	disabled := false
	base.Description = cur.Description
	base.Required = cur.Required
	base.Priority = string(cur.Priority)
	base.Enabled = &disabled
	base.Paths = slices.Clone(cur.Paths)
	base.Body = cur.Body
	base.ExpectedRevision = &rev
	return base, nil
}
