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

// Approve validates optional user overrides, writes or disables the target
// rule file under optimistic revision checking (returning ErrConflict on drift),
// and marks the proposal approved. It is idempotent if a prior process crashed
// between writing the rule file and persisting the queue update.
func (s *Store) Approve(id string, overrides contract.ApproveProposal) (contract.ApprovedProposal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return contract.ApprovedProposal{}, err
	}
	defer unlock()

	items, _ := s.readLocked()
	idx := findProposalIndex(items, id)
	if idx < 0 {
		return contract.ApprovedProposal{}, ErrNotFound
	}
	p := cloneProposal(items[idx])
	if p.Status != contract.ProposalStatusPending {
		return contract.ApprovedProposal{}, fmt.Errorf("%w: proposal %s is already %s", ErrConflict, id, p.Status)
	}
	if err := applyApproveOverrides(&p, overrides); err != nil {
		return contract.ApprovedProposal{}, err
	}
	saved, err := s.commitApprovedRule(p)
	if err != nil {
		return contract.ApprovedProposal{}, err
	}
	p.Status = contract.ProposalStatusApproved
	p.UpdatedAt = time.Now().UTC()
	items[idx] = p
	if err := s.writeLocked(items); err != nil {
		return contract.ApprovedProposal{}, err
	}
	return contract.ApprovedProposal{Proposal: cloneProposal(p), Rule: RuleInfo(saved)}, nil
}

func applyApproveOverrides(p *contract.RuleProposal, ov contract.ApproveProposal) error {
	retargeted := false
	if s := strings.TrimSpace(ov.Scope); s != "" && s != p.Scope {
		p.Scope = s
		retargeted = true
	}
	if slug := strings.TrimSpace(ov.Slug); slug != "" && slug != p.Slug {
		p.Slug = slug
		retargeted = true
	}
	if err := rules.ValidSlug(p.Slug); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err := applyContentOverrides(p, ov); err != nil {
		return err
	}
	if retargeted {
		if p.Action == contract.ProposalActionCreate {
			missing := ""
			p.ExpectedRevision = &missing
		} else {
			p.ExpectedRevision = nil
		}
	}
	return nil
}

func applyContentOverrides(p *contract.RuleProposal, ov contract.ApproveProposal) error {
	if ov.Description != nil {
		p.Description = strings.TrimSpace(*ov.Description)
	}
	if ov.Required != nil {
		p.Required = *ov.Required
	}
	if strings.TrimSpace(ov.Priority) != "" {
		pri, err := normalizePriority(ov.Priority)
		if err != nil {
			return err
		}
		p.Priority = string(pri)
	}
	if ov.Paths != nil {
		paths, err := validatePaths(*ov.Paths)
		if err != nil {
			return err
		}
		p.Paths = paths
	}
	if ov.Body != nil {
		p.Body = strings.TrimSpace(*ov.Body)
	}
	if p.Action != contract.ProposalActionDisable && strings.TrimSpace(p.Body) == "" {
		return fmt.Errorf("%w: body is required for %s", ErrInvalid, p.Action)
	}
	return nil
}

func (s *Store) commitApprovedRule(p contract.RuleProposal) (rules.Rule, error) {
	layer, rootDir, err := resolveTarget(p.Scope, s.globalDir, p.Workspace)
	if err != nil {
		return rules.Rule{}, err
	}
	if p.Action == contract.ProposalActionDisable {
		return s.commitDisable(layer, rootDir, p)
	}
	return s.commitSave(layer, rootDir, p)
}

func (s *Store) commitSave(layer rules.Layer, rootDir string, p contract.RuleProposal) (rules.Rule, error) {
	target := rules.Rule{
		Description: p.Description,
		Required:    p.Required,
		Priority:    rules.Priority(p.Priority),
		Enabled:     true,
		Paths:       slices.Clone(p.Paths),
		Body:        p.Body,
	}
	saved, err := s.rules.Save(rules.SaveRequest{
		Layer:            layer,
		RootDir:          rootDir,
		Slug:             p.Slug,
		Rule:             target,
		ExpectedRevision: p.ExpectedRevision,
	})
	if err == nil {
		return saved, nil
	}
	if !errors.Is(err, rules.ErrConflict) {
		return rules.Rule{}, translateRuleErr(err)
	}
	// [DATA-LOSS] if a previous approval crashed after renaming the rule file and before saving the queue, recognize the exact target bytes as idempotently committed.
	if cur, _, gerr := s.rules.Get(layer, rootDir, p.Slug); gerr == nil && sameRuleContent(cur, target) {
		return cur, nil
	}
	return rules.Rule{}, fmt.Errorf("%w: rule %q changed on disk since this proposal was created", ErrConflict, p.Slug)
}

func (s *Store) commitDisable(layer rules.Layer, rootDir string, p contract.RuleProposal) (rules.Rule, error) {
	saved, err := s.rules.SetEnabled(layer, rootDir, p.Slug, false, p.ExpectedRevision)
	if err == nil {
		return saved, nil
	}
	if !errors.Is(err, rules.ErrConflict) {
		return rules.Rule{}, translateRuleErr(err)
	}
	// [DATA-LOSS] recognize crash-idempotent disable when disk already carries the disabled copy of the same rule body.
	if cur, _, gerr := s.rules.Get(layer, rootDir, p.Slug); gerr == nil && !cur.Enabled && cur.Body == p.Body {
		return cur, nil
	}
	return rules.Rule{}, fmt.Errorf("%w: rule %q changed on disk since this proposal was created", ErrConflict, p.Slug)
}

func sameRuleContent(cur, want rules.Rule) bool {
	return cur.Description == want.Description &&
		cur.Required == want.Required &&
		cur.Priority == want.Priority &&
		cur.Enabled == want.Enabled &&
		slices.Equal(cur.Paths, want.Paths) &&
		cur.Body == want.Body
}

func translateRuleErr(err error) error {
	switch {
	case errors.Is(err, rules.ErrNotFound):
		return fmt.Errorf("%w: %v", ErrNotFound, err)
	case errors.Is(err, rules.ErrInvalid):
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	case errors.Is(err, rules.ErrConflict):
		return fmt.Errorf("%w: %v", ErrConflict, err)
	default:
		return err
	}
}
