// Package proposals manages the Daemon's durable non-blocking queue of rule
// change proposals created by the experimental remember tool.
package proposals

import (
	"crypto/rand"
	"encoding/hex"
	"slices"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/rules"
)

const proposalIDBytes = 8

func newProposalID() string {
	var raw [proposalIDBytes]byte
	_, _ = rand.Read(raw[:])
	return "rp_" + hex.EncodeToString(raw[:])
}

// proposalOf is a proposal to make the rule of its slug in scope read as r.
func proposalOf(scope string, r rules.Rule) contract.RuleProposal {
	return contract.RuleProposal{
		Scope:       scope,
		Description: r.Description,
		Required:    r.Required,
		Priority:    string(r.Priority),
		Enabled:     &r.Enabled,
		Paths:       slices.Clone(r.Paths),
		Body:        r.Body,
	}
}

// ruleOf is the rule that p makes. A proposal that does not say whether the rule
// is on turns it on, unless it is one to disable it.
func ruleOf(p contract.RuleProposal) rules.Rule {
	return rules.Rule{
		Description: p.Description,
		Required:    p.Required,
		Priority:    rules.Priority(p.Priority),
		Enabled:     p.Action != contract.ProposalActionDisable && (p.Enabled == nil || *p.Enabled),
		Paths:       slices.Clone(p.Paths),
		Body:        p.Body,
	}
}

// sameContent reports whether two rules say the same, whatever their files are.
func sameContent(a, b rules.Rule) bool {
	return a.Description == b.Description &&
		a.Required == b.Required &&
		a.Priority == b.Priority &&
		a.Enabled == b.Enabled &&
		slices.Equal(a.Paths, b.Paths) &&
		a.Body == b.Body
}

// sameRule reports whether two proposals change the same rule file. A global rule
// is one, from whatever workspace it is proposed.
func sameRule(a, b contract.RuleProposal) bool {
	return a.Scope == b.Scope && a.Slug == b.Slug && (a.Scope == contract.RuleScopeGlobal || a.Workspace == b.Workspace)
}

// sameChange reports whether two proposals ask for the same change of the same
// file.
func sameChange(a, b contract.RuleProposal) bool {
	return sameRule(a, b) &&
		a.Action == b.Action &&
		rules.RevisionOf(a.ExpectedRevision) == rules.RevisionOf(b.ExpectedRevision) &&
		sameContent(ruleOf(a), ruleOf(b))
}
