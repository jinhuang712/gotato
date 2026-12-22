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

// Approve validates optional user overrides, records the intended target before
// mutating the rule file under optimistic revision checking (returning
// ErrConflict on drift), and marks the proposal approved. If a prior approval
// crashed between committing the rule file and finalizing the queue, Approve
// reconciles the persisted intent deterministically.
func (s *Store) Approve(id string, overrides contract.ApproveProposal) (contract.ApprovedProposal, error) {
	var res contract.ApprovedProposal
	err := s.withLock(func() error {
		entries, idx, err := s.loadEntryLocked(id)
		if err != nil {
			return err
		}
		res, err = s.approveEntryLocked(entries, idx, overrides)
		return err
	})
	return res, err
}

func (s *Store) approveEntryLocked(entries []queueEntry, idx int, overrides contract.ApproveProposal) (contract.ApprovedProposal, error) {
	entry := &entries[idx]
	if res, handled, err := s.tryRecoverApproveLocked(entries, idx, overrides); handled {
		return res, err
	}
	if entry.Status != contract.ProposalStatusPending {
		return contract.ApprovedProposal{}, fmt.Errorf("%w: proposal %s is already %s", ErrConflict, entry.ID, entry.Status)
	}
	target := cloneProposal(entry.RuleProposal)
	if err := applyApproveOverrides(&target, overrides); err != nil {
		return contract.ApprovedProposal{}, err
	}
	if _, _, err := resolveTarget(target.Scope, s.globalDir, target.Workspace); err != nil {
		return contract.ApprovedProposal{}, err
	}
	return s.executeApproveCommit(entries, idx, target)
}

func (s *Store) executeApproveCommit(entries []queueEntry, idx int, target contract.RuleProposal) (contract.ApprovedProposal, error) {
	// [DATA-LOSS] persist the final approved target (with overrides) before mutating the rule file so crashes reconcile without duplicate writes.
	entries[idx].Commit = &approvalCommit{Target: cloneProposal(target)}
	if err := s.writeLocked(entries); err != nil {
		return contract.ApprovedProposal{}, err
	}
	saved, err := s.commitApprovedRule(target)
	if err != nil {
		entries[idx].Commit = nil
		_ = s.writeLocked(entries)
		return contract.ApprovedProposal{}, err
	}
	target.Status = contract.ProposalStatusApproved
	target.UpdatedAt = time.Now().UTC()
	entries[idx] = queueEntry{RuleProposal: target}
	if err := s.writeLocked(entries); err != nil {
		return contract.ApprovedProposal{}, err
	}
	return contract.ApprovedProposal{Proposal: cloneProposal(target), Rule: RuleInfo(saved)}, nil
}

func (s *Store) tryRecoverApproveLocked(entries []queueEntry, idx int, overrides contract.ApproveProposal) (contract.ApprovedProposal, bool, error) {
	entry := &entries[idx]
	if entry.Commit == nil {
		return contract.ApprovedProposal{}, false, nil
	}
	committed, ok := s.committedRuleOnDisk(entry.Commit.Target)
	if !ok {
		entry.Commit = nil
		return contract.ApprovedProposal{}, false, nil
	}
	orig := cloneProposal(entry.RuleProposal)
	final := cloneProposal(entry.Commit.Target)
	final.Status = contract.ProposalStatusApproved
	final.UpdatedAt = time.Now().UTC()
	entries[idx] = queueEntry{RuleProposal: final}
	if err := s.writeLocked(entries); err != nil {
		return contract.ApprovedProposal{}, true, err
	}
	if !overridesMatchCommitted(orig, final, overrides) {
		return contract.ApprovedProposal{}, true, fmt.Errorf("%w: proposal %s was already committed with different overrides", ErrConflict, final.ID)
	}
	return contract.ApprovedProposal{Proposal: cloneProposal(final), Rule: RuleInfo(committed)}, true, nil
}

func overridesMatchCommitted(orig, committed contract.RuleProposal, ov contract.ApproveProposal) bool {
	if isEmptyApproveOverrides(ov) {
		return true
	}
	candidate := cloneProposal(orig)
	if err := applyApproveOverrides(&candidate, ov); err != nil {
		return false
	}
	return candidate.Scope == committed.Scope &&
		candidate.Slug == committed.Slug &&
		sameRuleContent(proposalTargetRule(candidate), proposalTargetRule(committed))
}

func isEmptyApproveOverrides(ov contract.ApproveProposal) bool {
	return strings.TrimSpace(ov.Scope) == "" &&
		strings.TrimSpace(ov.Slug) == "" &&
		ov.Description == nil &&
		ov.Required == nil &&
		strings.TrimSpace(ov.Priority) == "" &&
		ov.Paths == nil &&
		ov.Body == nil
}

func (s *Store) reconcileEntriesLocked(entries []queueEntry) {
	changed := false
	for i := range entries {
		if s.reconcileEntryLocked(&entries[i]) {
			changed = true
		}
	}
	if changed {
		_ = s.writeLocked(entries)
	}
}

func (s *Store) reconcileEntryLocked(entry *queueEntry) bool {
	if entry.Commit == nil {
		return false
	}
	if _, ok := s.committedRuleOnDisk(entry.Commit.Target); !ok {
		return false
	}
	final := cloneProposal(entry.Commit.Target)
	final.Status = contract.ProposalStatusApproved
	final.UpdatedAt = time.Now().UTC()
	*entry = queueEntry{RuleProposal: final}
	return true
}

func (s *Store) committedRuleOnDisk(target contract.RuleProposal) (rules.Rule, bool) {
	layer, rootDir, err := resolveTarget(target.Scope, s.globalDir, target.Workspace)
	if err != nil {
		return rules.Rule{}, false
	}
	cur, _, err := s.rules.Get(layer, rootDir, target.Slug)
	if err != nil {
		return rules.Rule{}, false
	}
	if !sameRuleContent(cur, proposalTargetRule(target)) {
		return rules.Rule{}, false
	}
	return cur, true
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
	if retargeted && p.Action != contract.ProposalActionCreate {
		// [CONTRACT] retargeting update or disable would discard the reviewed ExpectedRevision and allow silent clobbering.
		return fmt.Errorf("%w: cannot change scope or slug when approving a %s proposal", ErrInvalid, p.Action)
	}
	if err := rules.ValidSlug(p.Slug); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err := applyContentOverrides(p, ov); err != nil {
		return err
	}
	if retargeted {
		missing := ""
		p.ExpectedRevision = &missing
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

func proposalTargetRule(p contract.RuleProposal) rules.Rule {
	enabled := proposalEnabledVal(p.Enabled)
	if p.Action == contract.ProposalActionDisable {
		enabled = false
	}
	return rules.Rule{
		Description: p.Description,
		Required:    p.Required,
		Priority:    rules.Priority(p.Priority),
		Enabled:     enabled,
		Paths:       slices.Clone(p.Paths),
		Body:        p.Body,
	}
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
	target := proposalTargetRule(p)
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
	// [DATA-LOSS] recognize crash-idempotent disable only when every field on disk matches the exact intended disabled rule.
	if cur, _, gerr := s.rules.Get(layer, rootDir, p.Slug); gerr == nil && sameRuleContent(cur, proposalTargetRule(p)) {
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
