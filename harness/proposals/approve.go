package proposals

import (
	"errors"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/refusal"
	"github.com/jinhuang712/gotato/harness/rules"
)

// Approve writes the rule of a pending proposal, with the changes the person made
// to it, and marks the proposal approved. A rule that is not as it was proposed
// from is ErrConflict. An approval that is sent again, such as one that was cut
// off before its answer, is answered as the one it was while its rule still says
// the same.
func (s *Store) Approve(id string, overrides contract.ApproveProposal) (contract.ApprovedProposal, error) {
	var out contract.ApprovedProposal
	err := s.open(func(q *queue) error {
		entry, err := q.find(id)
		if err != nil {
			return err
		}
		if entry.Status == contract.ProposalStatusApproved {
			out, err = s.repeated(entry.RuleProposal, overrides)
		} else {
			out, err = q.approve(id, overrides)
		}
		return err
	})
	return out, err
}

// repeated answers an approval of the proposal done, which is approved. It is
// refused when it asks for something else, or the rule was changed since.
func (s *Store) repeated(done contract.RuleProposal, overrides contract.ApproveProposal) (contract.ApprovedProposal, error) {
	asked := done
	if err := override(&asked, overrides); err != nil || asked.Scope != done.Scope || asked.Slug != done.Slug || !sameContent(ruleOf(asked), ruleOf(done)) {
		return contract.ApprovedProposal{}, conflict("proposal %s was already committed with different overrides", done.ID)
	}
	written, ok := s.written(done)
	if !ok {
		return contract.ApprovedProposal{}, conflict("proposal %s is already %s", done.ID, done.Status)
	}
	return contract.ApprovedProposal{Proposal: done, Rule: written.Info()}, nil
}

func (q *queue) approve(id string, overrides contract.ApproveProposal) (contract.ApprovedProposal, error) {
	entry, err := q.pending(id)
	if err != nil {
		return contract.ApprovedProposal{}, err
	}
	target := entry.RuleProposal
	if err := override(&target, overrides); err != nil {
		return contract.ApprovedProposal{}, err
	}
	dir, err := rules.DirFor(target.Scope, q.store.globalDir, target.Workspace)
	if err != nil {
		return contract.ApprovedProposal{}, refusedField(err)
	}
	// [DATA-LOSS] persist the final approved target (with overrides) before mutating the rule file so crashes reconcile without duplicate writes.
	entry.Commit = &approvalCommit{Target: target}
	if err := q.write(); err != nil {
		return contract.ApprovedProposal{}, err
	}
	saved, err := commit(dir, target)
	if err != nil {
		entry.Commit = nil
		// A write that fails leaves an intent whose rule is not on disk, which the next read passes over.
		_ = q.write()
		return contract.ApprovedProposal{}, err
	}
	entry.close(target, contract.ProposalStatusApproved)
	if err := q.write(); err != nil {
		return contract.ApprovedProposal{}, err
	}
	return contract.ApprovedProposal{Proposal: entry.RuleProposal, Rule: saved.Info()}, nil
}

// commit writes the rule that p makes in dir.
func commit(dir rules.Dir, p contract.RuleProposal) (saved rules.Rule, err error) {
	want, target := rules.RevisionOf(p.ExpectedRevision), ruleOf(p)
	if p.Action == contract.ProposalActionDisable {
		saved, err = dir.SetEnabled(p.Slug, want, false)
	} else {
		saved, err = dir.Save(p.Slug, want, target)
	}
	if !errors.Is(err, rules.ErrConflict) {
		return saved, err
	}
	// [DATA-LOSS] a rule that reads as asked already is one whose approval was cut off before the queue knew, so it is approved and not refused.
	if cur, err := dir.Get(p.Slug); err == nil && sameContent(cur, target) {
		return cur, nil
	}
	return rules.Rule{}, conflict("rule %q changed on disk since this proposal was created", p.Slug)
}

// override changes p to what the person approves of it.
func override(p *contract.RuleProposal, ov contract.ApproveProposal) error {
	scope, slug := p.Scope, p.Slug
	if asked := strings.TrimSpace(ov.Scope); asked != "" {
		p.Scope = asked
	}
	if asked := strings.TrimSpace(ov.Slug); asked != "" {
		p.Slug = asked
	}
	if p.Scope != scope || p.Slug != slug {
		if p.Action != contract.ProposalActionCreate {
			// [CONTRACT] retargeting update or disable would discard the reviewed ExpectedRevision and allow silent clobbering.
			return invalid("cannot change scope or slug when approving a %s proposal", p.Action)
		}
		p.ExpectedRevision = new(string)
	}
	if err := rules.ValidateSlug(p.Slug); err != nil {
		return invalid("%s", refusal.Text(err))
	}
	return overrideContent(p, ov)
}

func overrideContent(p *contract.RuleProposal, ov contract.ApproveProposal) error {
	if ov.Description != nil {
		p.Description = strings.TrimSpace(*ov.Description)
	}
	if ov.Required != nil {
		p.Required = *ov.Required
	}
	if strings.TrimSpace(ov.Priority) != "" {
		priority, err := rules.ParsePriority(ov.Priority)
		if err != nil {
			return refusedField(err)
		}
		p.Priority = string(priority)
	}
	if ov.Paths != nil {
		if err := rules.ValidateGlobs(*ov.Paths); err != nil {
			return refusedField(err)
		}
		p.Paths = *ov.Paths
	}
	if ov.Body != nil {
		p.Body = strings.TrimSpace(*ov.Body)
	}
	if p.Action != contract.ProposalActionDisable && strings.TrimSpace(p.Body) == "" {
		return invalid("body is required for %s", p.Action)
	}
	return nil
}
