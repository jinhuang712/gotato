// Package proposals manages the Daemon's durable non-blocking queue of rule
// change proposals created by the experimental remember tool.
package proposals

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/rules"
)

// Sentinel errors returned by proposal queue operations.
var (
	// ErrNotFound reports that no proposal exists with the requested ID.
	ErrNotFound = errors.New("proposals: not found")
	// ErrInvalid reports malformed proposal input, scope, action, or rule fields.
	ErrInvalid = errors.New("proposals: invalid")
	// ErrConflict reports a concurrent rule modification, duplicate rule, or
	// already-settled proposal.
	ErrConflict = errors.New("proposals: conflict")
)

const proposalIDBytes = 8

// EnqueueRequest is the validated input to queue one rule proposal.
type EnqueueRequest struct {
	SessionID string
	Workspace string
	Args      contract.RememberArgs
}

func validateAction(action string) error {
	switch action {
	case contract.ProposalActionCreate, contract.ProposalActionUpdate, contract.ProposalActionDisable:
		return nil
	default:
		return fmt.Errorf("%w: unsupported action %q (want create, update, or disable)", ErrInvalid, action)
	}
}

func resolveTarget(scope, globalDir, workspace string) (rules.Layer, string, error) {
	switch scope {
	case contract.RuleScopeGlobal:
		if strings.TrimSpace(globalDir) == "" {
			return "", "", fmt.Errorf("%w: no global configuration directory is configured", ErrInvalid)
		}
		return rules.LayerGlobal, globalDir, nil
	case contract.RuleScopeWorkspace:
		if strings.TrimSpace(workspace) == "" {
			return "", "", fmt.Errorf("%w: workspace-scoped rule requires a bound folder or named Workspace; use scope \"global\" for unbound conversations", ErrInvalid)
		}
		return rules.LayerWorkspace, workspace, nil
	default:
		return "", "", fmt.Errorf("%w: unsupported scope %q (want global or workspace)", ErrInvalid, scope)
	}
}

func normalizePriority(raw string) (rules.Priority, error) {
	p := rules.Priority(strings.TrimSpace(raw))
	if p == "" {
		return rules.PriorityNormal, nil
	}
	if !rules.ValidatePriority(p) {
		return "", fmt.Errorf("%w: unsupported priority %q (want high, normal, or low)", ErrInvalid, raw)
	}
	return p, nil
}

func validatePaths(paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	out := make([]string, len(paths))
	for i, pat := range paths {
		if err := rules.ValidateGlob(pat); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		out[i] = pat
	}
	return out, nil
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

// sameRule reports whether two proposals change the same rule file.
func sameRule(a, b contract.RuleProposal) bool {
	return a.Scope == b.Scope && a.Slug == b.Slug && (a.Scope == contract.RuleScopeGlobal || a.Workspace == b.Workspace)
}

func samePendingProposal(a, b contract.RuleProposal) bool {
	return a.Status == contract.ProposalStatusPending &&
		a.Scope == b.Scope &&
		a.Workspace == b.Workspace &&
		a.Slug == b.Slug &&
		a.Action == b.Action &&
		a.Description == b.Description &&
		a.Required == b.Required &&
		a.Priority == b.Priority &&
		boolPtrEqual(a.Enabled, b.Enabled) &&
		slices.Equal(a.Paths, b.Paths) &&
		a.Body == b.Body &&
		strPtrEqual(a.ExpectedRevision, b.ExpectedRevision)
}

func boolPtrEqual(a, b *bool) bool {
	if a == nil || b == nil {
		return proposalEnabledVal(a) == proposalEnabledVal(b)
	}
	return *a == *b
}

func proposalEnabledVal(v *bool) bool {
	return v == nil || *v
}

func strPtrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func newProposalID() string {
	var raw [proposalIDBytes]byte
	_, _ = rand.Read(raw[:])
	return "rp_" + hex.EncodeToString(raw[:])
}

// RuleInfo converts a parsed rules.Rule into its wire contract DTO.
func RuleInfo(r rules.Rule) contract.AtomicRuleInfo {
	return contract.AtomicRuleInfo{
		Key:         r.Key,
		Slug:        r.Slug,
		Layer:       string(r.Layer),
		Source:      r.Source,
		Path:        r.Path,
		Description: r.Description,
		Required:    r.Required,
		Priority:    string(r.Priority),
		Enabled:     r.Enabled,
		Paths:       slices.Clone(r.Paths),
		Body:        r.Body,
		Bytes:       r.Bytes,
		Hash:        r.Hash,
		Revision:    r.Revision,
	}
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
